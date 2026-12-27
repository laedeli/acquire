package config

import (
	"os"
	"testing"
)

// KAFKA_CERT_DIR is the one setting where empty differs from unset: empty
// selects plaintext brokers, unset keeps the certificate mount.
func TestKafkaCertDir(t *testing.T) {
	t.Run("unset keeps the mount", func(t *testing.T) {
		t.Setenv("KAFKA_CERT_DIR", "") // restores the variable afterwards
		os.Unsetenv("KAFKA_CERT_DIR")
		if got := Load().KafkaCertDir; got != "/etc/kafka-cert" {
			t.Errorf("KafkaCertDir = %q, want /etc/kafka-cert", got)
		}
	})
	t.Run("empty means plaintext", func(t *testing.T) {
		t.Setenv("KAFKA_CERT_DIR", "")
		if got := Load().KafkaCertDir; got != "" {
			t.Errorf("KafkaCertDir = %q, want empty", got)
		}
	})
	t.Run("a directory", func(t *testing.T) {
		t.Setenv("KAFKA_CERT_DIR", " /run/kafka ")
		if got := Load().KafkaCertDir; got != "/run/kafka" {
			t.Errorf("KafkaCertDir = %q, want /run/kafka", got)
		}
	})
}

// ACQUIRE_MANAGED_CLIENTS unset leaves the stored clients alone; set, even to
// nothing, is the deployment's declaration.
func TestManagedClientsDeclaration(t *testing.T) {
	t.Run("unset declares nothing", func(t *testing.T) {
		t.Setenv("ACQUIRE_MANAGED_CLIENTS", "")
		os.Unsetenv("ACQUIRE_MANAGED_CLIENTS")
		if c := Load(); c.ManagedClientsSet || c.ManagedClients != "" {
			t.Errorf("unset: set=%v %q", c.ManagedClientsSet, c.ManagedClients)
		}
	})
	t.Run("empty declares none", func(t *testing.T) {
		t.Setenv("ACQUIRE_MANAGED_CLIENTS", " ")
		if c := Load(); !c.ManagedClientsSet || c.ManagedClients != "" {
			t.Errorf("empty: set=%v %q", c.ManagedClientsSet, c.ManagedClients)
		}
	})
	t.Run("a list", func(t *testing.T) {
		t.Setenv("ACQUIRE_MANAGED_CLIENTS", `[{"id":"nzbget"}]`)
		if c := Load(); !c.ManagedClientsSet || c.ManagedClients != `[{"id":"nzbget"}]` {
			t.Errorf("list: set=%v %q", c.ManagedClientsSet, c.ManagedClients)
		}
	})
}

func TestCopyOnImportSettings(t *testing.T) {
	t.Setenv("ACQUIRE_ARRIVALS_ROOT", "/var/lib/katalog/.work/incoming/")
	t.Setenv("ACQUIRE_DOWNLOADS_RESERVE", "32212254720")
	c := Load()
	if c.ArrivalsRoot != "/var/lib/katalog/.work/incoming" || c.DownloadsReserveBytes != 30<<30 {
		t.Errorf("arrivals %q, reserve %d", c.ArrivalsRoot, c.DownloadsReserveBytes)
	}
	t.Setenv("ACQUIRE_DOWNLOADS_RESERVE", "30Gi")
	if got := Load().DownloadsReserveBytes; got != 0 {
		t.Errorf("a reserve that is no byte count = %d, want 0", got)
	}
	if got := Load().ReplaceRoot; got != "" {
		t.Errorf("the replace folder unset = %q, want none", got)
	}
	t.Setenv("ACQUIRE_REPLACE_ROOT", "/var/lib/katalog/.work/replace/")
	if got := Load().ReplaceRoot; got != "/var/lib/katalog/.work/replace" {
		t.Errorf("the replace folder = %q", got)
	}
	if got := Load().StorageRoots; len(got) != 0 {
		t.Errorf("further storages unset = %v, want none", got)
	}
	t.Setenv("ACQUIRE_STORAGE_ROOTS", " /var/lib/katalog-volumes/fast, /var/lib/katalog-volumes/slow ,")
	if got := Load().StorageRoots; len(got) != 2 || got[0] != "/var/lib/katalog-volumes/fast" || got[1] != "/var/lib/katalog-volumes/slow" {
		t.Errorf("further storages = %v", got)
	}
}

func TestClusterDomainFromResolvConf(t *testing.T) {
	cases := map[string]string{
		// What Kubernetes writes into a pod.
		"search media.svc.cluster.local svc.cluster.local cluster.local\nnameserver 172.30.0.10\noptions ndots:5\n": "cluster.local",
		"search media.svc.cluster.example. svc.cluster.example. cluster.example. lan\n":                             "cluster.example",
		// A laptop or a plain container: no cluster search domains.
		"nameserver 192.168.1.1\nsearch lan\n": "",
		"":                                     "",
		"# search svc.cluster.local\n":         "",
	}
	for in, want := range cases {
		if got := clusterDomainFrom(in); got != want {
			t.Errorf("clusterDomainFrom(%q) = %q, want %q", in, got, want)
		}
	}
}

// ACQUIRE_PLATFORM_URL keeps the scheme and host a browser is sent to, and
// nothing else; a bare host is https, and an address with no host is none.
func TestPlatformURL(t *testing.T) {
	for in, want := range map[string]string{
		"":                                    "",
		"https://zaentrum.example.org":        "https://zaentrum.example.org",
		"https://zaentrum.example.org/":       "https://zaentrum.example.org",
		"https://zaentrum.example.org/portal": "https://zaentrum.example.org",
		"http://zaentrum.localhost:8080":      "http://zaentrum.localhost:8080",
		"zaentrum.example.org":                "https://zaentrum.example.org",
		" zaentrum.example.org ":              "https://zaentrum.example.org",
		"ftp://zaentrum.example.org":          "",
		"https://":                            "",
		"/portal/":                            "",
	} {
		t.Setenv("ACQUIRE_PLATFORM_URL", in)
		if got := Load().PlatformURL; got != want {
			t.Errorf("ACQUIRE_PLATFORM_URL=%q: PlatformURL = %q, want %q", in, got, want)
		}
	}
}

// ACQUIRE_DOCS_URL is the docs' repository: unset, empty, malformed or not
// http(s) take the public one.
func TestDocsURL(t *testing.T) {
	for in, want := range map[string]string{
		"":                               DefaultDocsURL,
		"   ":                            DefaultDocsURL,
		"https://docs.example.org/a/b":   "https://docs.example.org/a/b",
		"https://docs.example.org/a/b/":  "https://docs.example.org/a/b",
		"http://docs.localhost:8080":     "http://docs.localhost:8080",
		"https://docs.example.org/a?q=1": "https://docs.example.org/a",
		"docs.example.org":               DefaultDocsURL,
		"ftp://docs.example.org/a":       DefaultDocsURL,
		"javascript:alert(1)":            DefaultDocsURL,
		"https://":                       DefaultDocsURL,
		"https://user:pw@example.org/a":  DefaultDocsURL,
		"https://exa mple.org/a":         DefaultDocsURL,
	} {
		t.Setenv("ACQUIRE_DOCS_URL", in)
		if got := Load().DocsURL; got != want {
			t.Errorf("ACQUIRE_DOCS_URL=%q: DocsURL = %q, want %q", in, got, want)
		}
	}
	if got := (Config{}).Docs(); got != DefaultDocsURL {
		t.Errorf("a Config with no address: Docs() = %q, want the default", got)
	}
}

// The commit the image build names is taken when it is a hash, and is empty
// where the build names none.
func TestCommit(t *testing.T) {
	old := Commit
	t.Cleanup(func() { Commit = old })
	for in, want := range map[string]string{
		"": "",
		"0123456789abcdef0123456789abcdef01234567": "0123456789abcdef0123456789abcdef01234567",
		" abcdef1 ":  "abcdef1",
		"main":       "",
		"abc":        "",
		"../../x":    "",
		"ABCDEF1234": "",
	} {
		Commit = in
		if got := Load().Commit; got != want {
			t.Errorf("Commit=%q: Config.Commit = %q, want %q", in, got, want)
		}
	}
}

// The "ready" notices are posted with a client of their own where one is
// set, and with the service client otherwise.
func TestNoticeClient(t *testing.T) {
	t.Setenv("ACQUIRE_SVC_CLIENT_ID", "example-svc")
	t.Setenv("ACQUIRE_SVC_CLIENT_SECRET", "svc-secret")
	t.Setenv("ACQUIRE_NOTICE_CLIENT_ID", "")
	t.Setenv("ACQUIRE_NOTICE_CLIENT_SECRET", "")
	if id, secret := Load().NoticeClient(); id != "example-svc" || secret != "svc-secret" {
		t.Errorf("without a notice client: %q %q", id, secret)
	}
	t.Setenv("ACQUIRE_NOTICE_CLIENT_ID", "example-notices")
	t.Setenv("ACQUIRE_NOTICE_CLIENT_SECRET", "notice-secret")
	if id, secret := Load().NoticeClient(); id != "example-notices" || secret != "notice-secret" {
		t.Errorf("with a notice client: %q %q", id, secret)
	}
}
