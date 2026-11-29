package main

import (
	"strings"
	"testing"
)

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		name  string
		bytes int64
		want  string
	}{
		{"zero", 0, "0 B"},
		{"bytes", 512, "512 B"},
		{"kib", 1536, "1.5 KiB"},
		{"mib", 5 * 1024 * 1024, "5.0 MiB"},
		{"gib", 2*1024*1024*1024 + 512*1024*1024, "2.50 GiB"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatBytes(tt.bytes); got != tt.want {
				t.Errorf("formatBytes(%d) = %q, want %q", tt.bytes, got, tt.want)
			}
		})
	}
}

func TestFormatSpeed(t *testing.T) {
	tests := []struct {
		name string
		bps  int64
		want string
	}{
		{"zero", 0, "0 B/s"},
		{"kib", 2048, "2.0 KiB/s"},
		{"mib", 2 * 1024 * 1024, "2.00 MiB/s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatSpeed(tt.bps); got != tt.want {
				t.Errorf("formatSpeed(%d) = %q, want %q", tt.bps, got, tt.want)
			}
		})
	}
}

func TestFormatTime(t *testing.T) {
	tests := []struct {
		name string
		secs int64
		want string
	}{
		{"zero", 0, "--:--"},
		{"negative", -5, "--:--"},
		{"too large", 86400 * 31, "--:--"},
		{"minutes and seconds", 125, "02m 05s"},
		{"hours and minutes", 3720, "1h 02m"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatTime(tt.secs); got != tt.want {
				t.Errorf("formatTime(%d) = %q, want %q", tt.secs, got, tt.want)
			}
		})
	}
}

func TestDetectQualityTier(t *testing.T) {
	tests := []struct {
		title string
		want  string
	}{
		{"Interstellar.2014.2160p.UHD.BluRay.REMUX", "Highest Quality (4K / UHD / Remux)"},
		{"Oppenheimer.2023.1080p.WEB-DL.x265", "High Quality (1080p / FHD / BD)"},
		{"Movie.2024.BluRay.x264", "High Quality (1080p / FHD / BD)"},
		{"Show.S01E01.720p.HDTV", "Medium Quality (720p / HD)"},
		{"New.Film.2025.480p.HDCAM", "Low Quality (480p / SD / CAM)"},
		{"Ubuntu 24.04 LTS Desktop amd64", "Standard / General Media"},
	}
	for _, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			if got := detectQualityTier(tt.title); got != tt.want {
				t.Errorf("detectQualityTier(%q) = %q, want %q", tt.title, got, tt.want)
			}
		})
	}
}

func TestDetectCodec(t *testing.T) {
	tests := []struct {
		title string
		want  string
	}{
		{"Movie.2024.1080p.AV1.Opus", "AV1"},
		{"Movie.2024.1080p.HEVC.x265", "HEVC (x265)"},
		{"Movie.2024.1080p.H.265", "HEVC (x265)"},
		{"Movie.2024.1080p.x264", "AVC (x264)"},
		{"Ubuntu.24.04.ISO", "Standard"},
	}
	for _, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			if got := detectCodec(tt.title); got != tt.want {
				t.Errorf("detectCodec(%q) = %q, want %q", tt.title, got, tt.want)
			}
		})
	}
}

func TestInjectTrackers(t *testing.T) {
	nonMagnet := "https://example.com/file.torrent"
	if got := injectTrackers(nonMagnet, "Test"); got != nonMagnet {
		t.Errorf("expected non-magnet URL unchanged, got %q", got)
	}

	magnet := "magnet:?xt=urn:btih:1234567890abcdef"
	got := injectTrackers(magnet, "My Video")
	if !strings.Contains(got, "&dn=My+Video") {
		t.Errorf("expected encoded dn parameter in %q", got)
	}
	if !strings.Contains(got, "&tr=") {
		t.Errorf("expected tracker parameters in %q", got)
	}
}

func TestCleanURLFileName(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"/path/to/My Movie (2024) [1080p].mkv", "My_Movie_2024_1080p.mkv"},
		{"???", "stream.mp4"},
		{"video_file", "video_file.mp4"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := cleanURLFileName(tt.input); got != tt.want {
				t.Errorf("cleanURLFileName(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
