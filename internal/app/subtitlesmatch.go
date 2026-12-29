package app

import (
	"context"
	"log"
	"slices"

	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// A title matched to another film in the catalog. The catalog says the
// title's ids with its subtitles, so every reading of them — before a search,
// before a match found earlier is downloaded, before a person's pick — sees
// it, with no call of its own: what was found by the ids before is dropped,
// each language the title lacks is wanted again at once, and what acquire
// attached by them is taken off.

// catalogIDs are the ids a title of kind is searched by, as the catalog's
// answer says them now: a movie's own; an episode's series', and its season
// and number where it says both. Zero where it says none: an older catalog, or
// a title it has not matched.
func catalogIDs(kind string, cat katalog.ItemSubtitles) store.SubtitleIDs {
	if kind != "episode" {
		return store.SubtitleIDs{IMDb: cat.ExternalIDs.IMDb(), TMDB: cat.ExternalIDs.Int("tmdb")}
	}
	ids := store.SubtitleIDs{IMDb: cat.SeriesExternalIDs.IMDb(), TMDB: cat.SeriesExternalIDs.Int("tmdb")}
	if cat.SeasonNumber != nil && cat.EpisodeNumber != nil {
		ids.Season, ids.Episode = *cat.SeasonNumber, *cat.EpisodeNumber
	}
	return ids
}

// namesTitle reports whether the answer names the title by any id, one it is
// searched by or not: named by TheTVDB's alone, the IMDb and TMDB ids it had
// are gone.
func namesTitle(kind string, cat katalog.ItemSubtitles) bool {
	if kind == "episode" {
		return len(cat.SeriesExternalIDs) > 0
	}
	return len(cat.ExternalIDs) > 0
}

// matchSubtitleTitle records the ids the catalog's answer says the title has
// now, and takes off, one after the other, what acquire attached by others; a
// removal that fails is tried again after a wait that grows. It answers the
// catalog's answer without what was taken off, and the title as it is searched
// now. An answer without ids changes nothing, nor does one about another item:
// an episode another's file covers is answered with that one's ids and numbers.
func (s *Service) matchSubtitleTitle(ctx context.Context, t store.SubtitleTitle, cat katalog.ItemSubtitles,
	langs []string) (katalog.ItemSubtitles, store.SubtitleTitle, error) {
	ids := catalogIDs(t.Kind, cat)
	if cat.ItemID != t.ItemID || !ids.Known() && !namesTitle(t.Kind, cat) {
		// nothing is removed by such an answer: a removal that is due waits
		return cat, t, s.st.SubtitleTakeOffFailed(ctx, t.ItemID)
	}
	m, err := s.st.MatchSubtitleTitle(ctx, t.ItemID, ids)
	if err != nil {
		return cat, t, err
	}
	if m.Anew {
		log.Printf("acquire: subtitles: %s: matched anew", t.ItemID)
		s.notify()
	}
	off := map[string]bool{}
	left := false
	for _, w := range m.TakeOff {
		k := store.SubtitleKey{ItemID: t.ItemID, Language: w.Language}
		if err := s.takeOffSubtitle(ctx, k, w.SubtitleID, langs); err != nil {
			left = true
			log.Printf("acquire: subtitles: %s %s: the subtitle found by the title's old ids is not taken off yet: %v", t.ItemID, w.Language, err)
			continue
		}
		off[w.SubtitleID] = true
		log.Printf("acquire: subtitles: %s %s: taken off the subtitle found by the title's old ids", t.ItemID, w.Language)
	}
	if len(m.TakeOff) > 0 {
		note := s.st.SubtitleTakeOffDone
		if left {
			note = s.st.SubtitleTakeOffFailed
		}
		if err := note(ctx, t.ItemID); err != nil {
			return cat, t, err
		}
	}
	// an answer read before another instance took one off still lists it
	wants, err := s.st.SubtitleWantsOf(ctx, t.ItemID)
	if err != nil {
		return cat, t, err
	}
	for _, w := range wants {
		if w.TakenOff != "" {
			off[w.TakenOff] = true
		}
	}
	cat.Subtitles = slices.DeleteFunc(slices.Clone(cat.Subtitles), func(sub katalog.CatalogSubtitle) bool { return off[sub.ID] })
	return cat, m.Title, nil
}

// takeOffSubtitle removes a subtitle acquire attached by the ids the title had
// before: the catalog asked to remove it, another looked for at once, its file
// not kept from being taken again (the title may be matched back). In a
// language no longer the instance's, its want goes with it.
func (s *Service) takeOffSubtitle(ctx context.Context, k store.SubtitleKey, subtitleID string, langs []string) error {
	if err := s.kc.DetachSubtitle(ctx, k.ItemID, subtitleID); err != nil {
		return err
	}
	if len(langs) > 0 && !slices.Contains(langs, k.Language) {
		return s.st.DropSubtitleWant(ctx, k)
	}
	return s.st.ForgetTakenOffSubtitle(ctx, k, subtitleID)
}
