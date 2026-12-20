package main

import (
	"os"
	"path/filepath"
	"testing"
)

func unsetEnvForTest(t *testing.T, key string) {
	t.Helper()
	old, ok := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if ok {
			_ = os.Setenv(key, old)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

func TestLoadDotEnv(t *testing.T) {
	keys := []string{
		"DECKPOST_TEST_A", "DECKPOST_TEST_B", "DECKPOST_TEST_C",
		"DECKPOST_TEST_D", "DECKPOST_TEST_E", "DECKPOST_TEST_F",
		"DECKPOST_TEST_G", "DECKPOST_TEST_OK",
	}
	for _, key := range keys {
		unsetEnvForTest(t, key)
	}
	t.Setenv("DECKPOST_TEST_C", "from-shell")

	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	content := "# comment\r\n" +
		"\r\n" +
		"DECKPOST_TEST_A = plain value # inline comment\r\n" +
		"export DECKPOST_TEST_B=\"line1\\nline2\" # trailing\r\n" +
		"DECKPOST_TEST_C=ignored because shell wins\r\n" +
		"DECKPOST_TEST_D='single # not a comment'\r\n" +
		"DECKPOST_TEST_E=\r\n" +
		"DECKPOST_TEST_G=escaped\\value\r\n" +
		"DECKPOST_TEST_OK=still-loaded\r\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := loadDotEnv(path); err != nil {
		t.Fatalf("loadDotEnv: %v", err)
	}

	want := map[string]string{
		"DECKPOST_TEST_A":  "plain value",
		"DECKPOST_TEST_B":  "line1\nline2",
		"DECKPOST_TEST_C":  "from-shell",
		"DECKPOST_TEST_D":  "single # not a comment",
		"DECKPOST_TEST_E":  "",
		"DECKPOST_TEST_G":  "escaped\\value",
		"DECKPOST_TEST_OK": "still-loaded",
	}
	for key, expected := range want {
		got, ok := os.LookupEnv(key)
		if !ok {
			t.Errorf("%s not set", key)
			continue
		}
		if got != expected {
			t.Errorf("%s = %q, want %q", key, got, expected)
		}
	}
	if _, ok := os.LookupEnv("DECKPOST_TEST_F"); ok {
		t.Errorf("malformed .env content should not be loaded")
	}
}

func TestLoadDotEnvMalformed(t *testing.T) {
	keys := []string{"DECKPOST_TEST_F"}
	for _, key := range keys {
		unsetEnvForTest(t, key)
	}
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("DECKPOST_TEST_F=\"unterminated\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := loadDotEnv(path); err == nil {
		t.Fatal("expected an error for an unterminated quote")
	}
}

func TestLoadDotEnvMissingFile(t *testing.T) {
	if err := loadDotEnv(filepath.Join(t.TempDir(), "missing.env")); err != nil {
		t.Fatalf("missing .env should be ignored, got %v", err)
	}
}
