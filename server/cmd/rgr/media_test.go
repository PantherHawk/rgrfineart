package main

import "testing"

func TestImageStorage(t *testing.T) {
	for _, k := range []string{"R2_ACCOUNT_ID", "R2_ACCESS_KEY_ID", "R2_SECRET_ACCESS_KEY", "R2_IMAGES_BUCKET", "R2_PRIVATE_BUCKET", "MEDIA_DIR"} {
		t.Setenv(k, "")
	}
	if _, files, err := imageStorage(t.TempDir()+"/rgr.db", ""); err != nil || files == nil {
		t.Errorf("default is local disk, served by us: %v", err)
	}
	t.Setenv("R2_IMAGES_BUCKET", "img")
	t.Setenv("R2_PRIVATE_BUCKET", "private")
	if _, _, err := imageStorage("x.db", "https://img.example"); err == nil {
		t.Error("half-configured R2 must not fall back to disk")
	}
	t.Setenv("R2_ACCOUNT_ID", "a")
	t.Setenv("R2_ACCESS_KEY_ID", "k")
	t.Setenv("R2_SECRET_ACCESS_KEY", "s")
	if _, files, err := imageStorage("x.db", "https://img.example"); err != nil || files != nil {
		t.Errorf("r2: %v", err)
	}
	t.Setenv("R2_PRIVATE_BUCKET", "img")
	if _, _, err := imageStorage("x.db", "https://img.example"); err == nil {
		t.Error("gated files must not share the public bucket")
	}
}
