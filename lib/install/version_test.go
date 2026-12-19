package install

import "testing"

func TestCompareVersion(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"0.26.38", "0.26.39", -1},
		{"0.26.39", "v0.26.39", 0},
		{"0.27.0", "0.26.39", 1},
		{"1.0", "0.99.99", 1},
		{"v1.2.3", "1.2.3", 0},
		{"0.26.41", "custom-v0.26.41.1", -1},
		{"0.26.41.1", "custom-v0.26.41.1", 0},
		{"0.26.41.2", "custom-v0.26.41.1", 1},
		{"v0.26.42", "custom-v0.26.41.9", 1},
	}
	for _, tt := range tests {
		if got := compareVersion(tt.a, tt.b); got != tt.want {
			t.Errorf("compareVersion(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestUpdateSourceDefaults(t *testing.T) {
	if got := UpdateRepo(); got != "1091062720/nps" {
		t.Fatalf("UpdateRepo() = %q", got)
	}
	channel := UpdateChannel("custom-v0.26.41.1")
	if channel["release_url"] != "https://github.com/1091062720/nps/releases/tag/custom-v0.26.41.1" {
		t.Fatalf("unexpected release url: %q", channel["release_url"])
	}
	if !IsValidReleaseTag("custom-v0.26.41.1") {
		t.Fatal("valid release tag rejected")
	}
	for _, bad := range []string{"", "../x", "a/b", "x y", "-bad"} {
		if IsValidReleaseTag(bad) {
			t.Fatalf("invalid release tag %q accepted", bad)
		}
	}
}
