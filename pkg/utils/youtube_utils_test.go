package utils

import "testing"

func TestExtractVideoID(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "youtube watch url",
			input: "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
			want:  "dQw4w9WgXcQ",
		},
		{
			name:  "youtu.be short url",
			input: "https://youtu.be/dQw4w9WgXcQ?t=10",
			want:  "dQw4w9WgXcQ",
		},
		{
			name:  "raw youtube id",
			input: "dQw4w9WgXcQ",
			want:  "dQw4w9WgXcQ",
		},
		{
			name:  "bilibili url with numeric page",
			input: "https://www.bilibili.com/video/BV1xx411c7mD?p=2",
			want:  "BV1xx411c7mD_p2",
		},
		{
			name:  "b23.tv short url",
			input: "https://b23.tv/BV1xx411c7mD",
			want:  "BV1xx411c7mD",
		},
		{
			name:  "bilibili url ignores unsafe page traversal",
			input: "https://www.bilibili.com/video/BV1xx411c7mD?p=/../../etc",
			want:  "BV1xx411c7mD",
		},
		{
			name:  "invalid url returns empty instead of unknown",
			input: "://bad-url",
			want:  "",
		},
		{
			name:  "unsupported host returns empty",
			input: "https://example.com/video/123",
			want:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ExtractVideoID(tt.input); got != tt.want {
				t.Fatalf("ExtractVideoID(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
