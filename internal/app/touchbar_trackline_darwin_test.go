//go:build darwin

package app

import (
	"testing"

	"lilt/internal/lyrics"
	"lilt/internal/player"
	"lilt/internal/qqmusic"
)

func TestTrackLine(t *testing.T) {
	tests := []struct {
		name  string
		track qqmusic.Track
		want  string
	}{
		{
			name:  "title and artist",
			track: qqmusic.Track{Name: "夜的钢琴曲", Artists: []qqmusic.Artist{{Name: "石进"}}},
			want:  "夜的钢琴曲 - 石进",
		},
		{
			name: "several artists keep the comma the rest of the UI uses",
			track: qqmusic.Track{Name: "Prayer", Artists: []qqmusic.Artist{
				{Name: "a"}, {Name: "b"},
			}},
			want: "Prayer - a, b",
		},
		{
			name:  "no artist leaves the title alone",
			track: qqmusic.Track{Name: "Prayer"},
			want:  "Prayer",
		},
		{
			name:  "blank names do not leave a dangling separator",
			track: qqmusic.Track{Name: " Prayer ", Artists: []qqmusic.Artist{{Name: " "}, {Name: "a"}}},
			want:  "Prayer - a",
		},
		{
			name:  "nothing left to name",
			track: qqmusic.Track{},
			want:  "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := trackLine(&tc.track); got != tc.want {
				t.Fatalf("trackLine(%+v)=%q, want %q", tc.track, got, tc.want)
			}
		})
	}
}

func touchBarFor(t *testing.T) (*touchBarLyrics, *player.Player) {
	t.Helper()
	pl := &player.Player{}
	pl.Cue([]qqmusic.Track{{
		Name:    "夜的钢琴曲",
		Artists: []qqmusic.Artist{{Name: "石进"}},
	}})
	return &touchBarLyrics{a: &app{pl: pl}}, pl
}

// Instrumental tracks carry only QQ's placeholder, so the bar must name the
// track instead of showing the "暂无歌词" notice.
func TestLyricLineInstrumentalNamesTheTrack(t *testing.T) {
	tb, pl := touchBarFor(t)
	pl.SetInstrumentalLyrics()
	if got, _ := tb.lyricLine(); got != "夜的钢琴曲 - 石进" {
		t.Fatalf("instrumental lyricLine()=%q, want title - artist", got)
	}
}

// A track whose lyrics never arrive reads the same way.
func TestLyricLineMissingLyricsNameTheTrack(t *testing.T) {
	tb, pl := touchBarFor(t)
	pl.SetLyrics(nil)
	if got, _ := tb.lyricLine(); got != "夜的钢琴曲 - 石进" {
		t.Fatalf("empty lyricLine()=%q, want title - artist", got)
	}
}

// Before the lyric arrives the bar already names the track, as it did with
// the title alone: no empty or notice-only frame on a track switch.
func TestLyricLineWhileLoadingNamesTheTrack(t *testing.T) {
	tb, _ := touchBarFor(t)
	if got, _ := tb.lyricLine(); got != "夜的钢琴曲 - 石进" {
		t.Fatalf("loading lyricLine()=%q, want title - artist", got)
	}
}

// Sung lyrics still win over the track name.
func TestLyricLineKeepsSungLyric(t *testing.T) {
	tb, pl := touchBarFor(t)
	pl.Hold(0)
	pl.SetLyrics([]lyrics.Line{{At: 0, Text: "第一句"}})
	if got, _ := tb.lyricLine(); got != "第一句" {
		t.Fatalf("lyricLine()=%q, want the sung line", got)
	}
}
