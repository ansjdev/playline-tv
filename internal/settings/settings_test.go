package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeURL(t *testing.T) {
	cases := map[string]string{
		"exemplo.com":               "https://exemplo.com/",
		"  exemplo.com/painel?x=1 ": "https://exemplo.com/painel?x=1",
		"http://192.168.0.10:3000":  "http://192.168.0.10:3000/",
		"192.168.0.10:3000/tv":      "http://192.168.0.10:3000/tv",
		"https://a.b.c/":            "https://a.b.c/",
		"tv.local":                  "http://tv.local/",
	}
	for in, want := range cases {
		got, err := NormalizeURL(in)
		if err != nil || got != want {
			t.Errorf("NormalizeURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "ftp://x.com", "javascript:alert(1)", "netflix", "a b.com"} {
		if got, err := NormalizeURL(bad); err == nil {
			t.Errorf("NormalizeURL(%q) = %q, want error", bad, got)
		}
	}
}

func TestLooksLikeURL(t *testing.T) {
	yes := []string{"netflix.com", "https://x.y", "192.168.0.10:8080", "exemplo.com.br/a"}
	no := []string{"netflix", "como fazer bolo", "", "v1.2", "1.5"}
	for _, s := range yes {
		if !LooksLikeURL(s) {
			t.Errorf("%q should look like a URL", s)
		}
	}
	for _, s := range no {
		if LooksLikeURL(s) {
			t.Errorf("%q should be a search", s)
		}
	}
}

func TestValidateClampsSizeAndRejectsBadValues(t *testing.T) {
	s := Defaults()
	s.Size = 3 // below the 7.5rem minimum of the full bottom bar
	if err := s.Validate(); err != nil || s.Size != 7.5 {
		t.Fatalf("size not clamped to minimum: %v %v", s.Size, err)
	}
	s.Size = 9.3
	s.Validate()
	if s.Size != 9.5 {
		t.Fatalf("size not rounded to 0.5 steps: %v", s.Size)
	}
	s.Position, s.Mode, s.Size = "left", "full", 10
	s.Validate()
	if s.EffectiveSize() != 22 {
		t.Fatalf("vertical minimum wrong: %v", s.EffectiveSize())
	}
	s.Mode, s.Size = "inline", 0
	s.Validate()
	if s.EffectiveSize() != 5.5 {
		t.Fatalf("one line on the side should be a thin rail: %v", s.EffectiveSize())
	}
	for _, mutate := range []func(*Settings){
		func(s *Settings) { s.Position = "middle" },
		func(s *Settings) { s.Mode = "big" },
		func(s *Settings) { s.IdleReleaseMin = 7 },
		func(s *Settings) { s.JamLink = "https://evil.example/jam" },
		func(s *Settings) { s.Page = "other" },
		func(s *Settings) { s.SiteURL = "javascript:alert(1)" },
	} {
		b := Defaults()
		mutate(&b)
		if err := b.Validate(); err == nil {
			t.Errorf("expected error for %+v", b)
		}
	}
}

func TestSitePageWithoutURLFallsBackToStartScreen(t *testing.T) {
	s := Defaults()
	s.Page = PageSite
	if err := s.Validate(); err != nil || s.Page != PageNone {
		t.Fatalf("got page %q err %v", s.Page, err)
	}
}

func TestStorePersistsAndNotifies(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	var got []Settings
	st.OnChange(func(s Settings) { got = append(got, s) })
	if _, err := st.Update(func(s *Settings) { s.Page, s.SiteURL = PageSite, "exemplo.com" }); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Update(func(s *Settings) { s.Mode = "wrong" }); err == nil {
		t.Fatal("invalid update accepted")
	}
	if len(got) != 1 || got[0].SiteURL != "https://exemplo.com/" {
		t.Fatalf("listeners: %+v", got)
	}
	again, err := Open(dir, false)
	if err != nil || again.Get().SiteURL != "https://exemplo.com/" || again.Get().Mode != "full" {
		t.Fatalf("not persisted: %+v %v", again.Get(), err)
	}
}

func TestHTMLIsDefaultPageWhenProvided(t *testing.T) {
	st, _ := Open(t.TempDir(), true)
	if st.Get().Page != PageHTML {
		t.Fatalf("page = %q", st.Get().Page)
	}
}

func TestCorruptFileIsAnError(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{"), 0o644)
	if _, err := Open(dir, false); err == nil {
		t.Fatal("expected error")
	}
}

func TestMergeJSON(t *testing.T) {
	s := Defaults()
	if err := MergeJSON(&s, []byte(`{"mode":"inline","lyrics":false}`)); err != nil {
		t.Fatal(err)
	}
	if s.Mode != "inline" || s.Lyrics || !s.Jam {
		t.Fatalf("merge wrong: %+v", s)
	}
	if err := MergeJSON(&s, []byte(`{"admin":true}`)); err == nil {
		t.Fatal("unknown field accepted")
	}
	if err := MergeJSON(&s, []byte(`{"size":"big"}`)); err == nil {
		t.Fatal("wrong type accepted")
	}
	if Defaults().Stretch {
		t.Fatal("stretching starts on")
	}
	if !Defaults().UpNext {
		t.Fatal("the next song starts hidden")
	}
	if err := MergeJSON(&s, []byte(`{"upNext":false}`)); err != nil || s.UpNext {
		t.Fatalf("upNext not merged: %v %+v", err, s)
	}
	if err := MergeJSON(&s, []byte(`{"stretch":true}`)); err != nil || !s.Stretch {
		t.Fatalf("stretch not merged: %v %+v", err, s)
	}
}

func TestNewPositionOrModeStartsAtTheMinimumSize(t *testing.T) {
	cases := []struct {
		name  string
		from  Settings
		patch string
		want  float64 // effective size after the patch
	}{
		{"side to bottom", Settings{Position: "left", Mode: "full", Size: 30}, `{"position":"bottom"}`, MinSize("full", "bottom")},
		{"bottom to side", Settings{Position: "bottom", Mode: "full", Size: 12}, `{"position":"right"}`, MinSize("full", "right")},
		{"top to bottom", Settings{Position: "top", Mode: "full", Size: 12}, `{"position":"bottom"}`, MinSize("full", "bottom")},
		{"full to inline", Settings{Position: "bottom", Mode: "full", Size: 12}, `{"mode":"inline"}`, MinSize("inline", "bottom")},
		{"size sent with the position", Settings{Position: "left", Mode: "full", Size: 30}, `{"position":"bottom","size":9}`, 9},
		{"same position kept", Settings{Position: "bottom", Mode: "full", Size: 12}, `{"position":"bottom"}`, 12},
		{"other field", Settings{Position: "left", Mode: "full", Size: 30}, `{"lyrics":false}`, 30},
	}
	for _, c := range cases {
		s := c.from
		s.Page, s.IdleReleaseMin = PageNone, 30
		if err := MergeJSON(&s, []byte(c.patch)); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if err := s.Validate(); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := s.EffectiveSize(); got != c.want {
			t.Errorf("%s: size %v, want %v", c.name, got, c.want)
		}
	}
}
