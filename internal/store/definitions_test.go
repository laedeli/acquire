package store

import (
	"bytes"
	"context"
	"testing"
	"time"
)

// 065 over an install with search sources: every source reads as a newznab
// one with no definition, settings or secrets, keeps what it had, and a boot
// after that changes nothing and does not fail.
func TestMigrate065OverExistingSources(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	migrateUpTo(t, pool, "065_source_definitions.sql")
	if _, err := pool.Exec(ctx, `
		INSERT INTO indexers (name, protocol, base_url, api_key_ct, api_key_kid, categories, priority)
		SELECT 'source '||g, CASE WHEN g % 2 = 0 THEN 'usenet' ELSE 'torrent' END, 'https://source'||g||'.test',
		       '\x01'::bytea, 'k1', '{"movie":[2000],"tv":[5000]}', g
		  FROM generate_series(1, 40) g`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := migrate(ctx, pool); err != nil {
			t.Fatalf("boot %d: %v", i+1, err)
		}
	}
	s := &Store{pool: pool}
	rows, err := s.ListIndexers(ctx)
	if err != nil || len(rows) != 40 {
		t.Fatalf("sources: %d %v", len(rows), err)
	}
	for _, ix := range rows {
		if ix.Kind != KindNewznab || ix.Definition != "" || len(ix.Settings) != 0 || len(ix.Secrets) != 0 ||
			!bytes.Equal(ix.APIKeyCT, []byte{1}) || ix.Revision != 1 {
			t.Fatalf("after 065: %+v", ix)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE indexers SET kind = 'other' WHERE id = $1`, rows[0].ID); err == nil {
		t.Fatal("a kind outside newznab and definition was stored")
	}
}

func TestDefinitionSourceRoundTrip(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	id, err := s.NextIndexerID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Second)
	ix, err := s.CreateIndexer(ctx, Indexer{
		ID: id, Kind: KindDefinition, Name: "site", Protocol: "torrent", BaseURL: "https://site.test/",
		Categories: IndexerCategories{Movie: []int{2000}, TV: []int{5000}}, Enabled: true,
		Definition: "id: site\n", Settings: map[string]string{"username": "u", "freeleech": "true"},
		Secrets: map[string]SealedSetting{"password": {CT: []byte("sealed-pw"), KID: "k1", UpdatedAt: at}},
	}, SecretWrite{}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if ix.Kind != KindDefinition || ix.Definition != "id: site\n" || ix.Settings["username"] != "u" || ix.APIPath != "" ||
		!bytes.Equal(ix.Secrets["password"].CT, []byte("sealed-pw")) || !ix.Secrets["password"].UpdatedAt.Equal(at) || ix.APIKeyCT != nil {
		t.Fatalf("created: %+v", ix)
	}

	// An update writes the definition, settings and secrets as given; the
	// kind stays.
	ix.Kind = KindNewznab
	ix.Definition = "id: site\nname: Site\n"
	ix.Settings = map[string]string{"username": "v"}
	ix.Secrets = map[string]SealedSetting{"password": {CT: []byte("sealed-2"), KID: "k2", UpdatedAt: at}, "cookie": {CT: []byte("c"), KID: "k2", UpdatedAt: at}}
	upd, err := s.UpdateIndexer(ctx, ix, SecretWrite{}, ix.Revision, false, "bob")
	if err != nil {
		t.Fatal(err)
	}
	if upd.Kind != KindDefinition || upd.Definition != "id: site\nname: Site\n" || upd.Settings["username"] != "v" ||
		len(upd.Settings) != 1 || len(upd.Secrets) != 2 || upd.Secrets["password"].KID != "k2" || upd.Revision != 2 {
		t.Fatalf("updated: %+v", upd)
	}

	// A newznab source's update leaves those columns alone, whatever it
	// carries.
	nid, _ := s.NextIndexerID(ctx)
	nz, err := s.CreateIndexer(ctx, Indexer{ID: nid, Name: "api", Protocol: "usenet", BaseURL: "https://api.test", APIPath: "/api",
		Enabled: true}, SecretWrite{}, "alice")
	if err != nil || nz.Kind != KindNewznab {
		t.Fatalf("newznab: %+v %v", nz, err)
	}
	nz.Definition, nz.Settings = "changed", map[string]string{"x": "y"}
	nz2, err := s.UpdateIndexer(ctx, nz, SecretWrite{Op: SecretKeep}, nz.Revision, false, "bob")
	if err != nil {
		t.Fatal(err)
	}
	if nz2.Kind != KindNewznab || nz2.Definition != "" || len(nz2.Settings) != 0 {
		t.Fatalf("a newznab update wrote definition columns: %+v", nz2)
	}
	if err := s.DeleteIndexer(ctx, upd.ID, upd.Revision, "carol"); err != nil {
		t.Fatal(err)
	}
}
