package types

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func TestDockerConfigExampleParsesTenCosConfigSnakeCase(t *testing.T) {
	examplePath := filepath.Join("..", "..", "..", "docker", "config.toml.example")
	raw, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatalf("read docker/config.toml.example: %v", err)
	}
	// Replace empty COS fields with non-empty values to prove TOML keys bind to struct fields
	patched := string(raw)
	patched = strings.Replace(patched, `enabled = false`, `enabled = true`, 1)
	patched = strings.Replace(patched, `cos_bucket_url = ""`, `cos_bucket_url = "https://bucket.cos.ap-shanghai.myqcloud.com"`, 1)
	patched = strings.Replace(patched, `cos_secret_id = ""`, `cos_secret_id = "sid-123"`, 1)
	patched = strings.Replace(patched, `cos_secret_key = ""`, `cos_secret_key = "skey-456"`, 1)
	patched = strings.Replace(patched, `cos_region = ""`, `cos_region = "ap-shanghai"`, 1)
	patched = strings.Replace(patched, `cos_bucket = ""`, `cos_bucket = "my-bucket"`, 1)

	cfg := NewDefaultConfig()
	if _, err := toml.Decode(patched, cfg); err != nil {
		t.Fatalf("decode docker/config.toml.example: %v", err)
	}
	if cfg.TenCosConfig == nil || cfg.TenCosConfig.CosSecretId != "sid-123" || cfg.TenCosConfig.CosBucket != "my-bucket" || cfg.TenCosConfig.CosRegion != "ap-shanghai" {
		t.Fatalf("TenCosConfig fields failed to parse from docker/config.toml.example: %+v", cfg.TenCosConfig)
	}
}
