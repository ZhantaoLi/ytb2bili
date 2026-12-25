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
			name:  "douyin video url",
			input: "https://www.douyin.com/video/7400123456789012345",
			want:  "dy_7400123456789012345",
		},
		{
			name:  "douyin short share url",
			input: "https://v.douyin.com/iRNBho6u/",
			want:  "dy_iRNBho6u",
		},
		{
			name:  "iesdouyin share url",
			input: "https://www.iesdouyin.com/share/video/7400123456789012345/",
			want:  "dy_7400123456789012345",
		},
		{
			name:  "douyin modal_id url",
			input: "https://www.douyin.com/discover?modal_id=7400999888777666555",
			want:  "dy_7400999888777666555",
		},
		{
			name:  "douyin copied share text",
			input: "7.12 复制打开抖音 https://v.douyin.com/iRNBho6u/ 看看这个视频",
			want:  "dy_iRNBho6u",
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
