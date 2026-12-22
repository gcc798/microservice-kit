package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTemporaryAttachmentTTL(t *testing.T) {
	template, err := os.ReadFile("../../conf.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "conf.dev.yaml"), template, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MS_K_APP_ENV", "dev")
	const key = "MS_K_WORKERS_EXPIRED_ATTACHMENT_CLEANUP_TEMPORARY_TTL_HOURS"
	t.Setenv(key, "36")
	cfg, _, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workers.ExpiredAttachmentCleanup.TemporaryTTLHours != 36 {
		t.Fatal("配置未生效")
	}
	t.Setenv(key, "0")
	if _, _, err := Load(dir); err == nil {
		t.Fatal("允许零小时临时期限")
	}
}
