package main

import (
	"io"
	"strings"
	"testing"
	"time"
)

func TestReadAPIKeyLineNewlineTerminated(t *testing.T) {
	key, err := readAPIKeyLine(strings.NewReader("test-key-one\ntest-key-two\n"))
	if err != nil {
		t.Fatalf("readAPIKeyLine: %v", err)
	}
	if key != "test-key-one" {
		t.Fatalf("expected first line only, got %q", key)
	}
}

// Regression test: a newline-terminated key must return without
// waiting for EOF, so pasting a key and pressing Enter in a terminal
// (or a pipe that stays open) does not hang.
func TestReadAPIKeyLineDoesNotWaitForEOF(t *testing.T) {
	reader, writer := io.Pipe()
	defer func() { _ = reader.Close() }()
	go func() {
		_, _ = io.WriteString(writer, "test-key\n")
		// Deliberately keep the pipe open: no EOF.
	}()

	type result struct {
		key string
		err error
	}
	done := make(chan result, 1)
	go func() {
		key, err := readAPIKeyLine(reader)
		done <- result{key, err}
	}()

	select {
	case res := <-done:
		if res.err != nil {
			t.Fatalf("readAPIKeyLine: %v", res.err)
		}
		if res.key != "test-key" {
			t.Fatalf("expected %q, got %q", "test-key", res.key)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("readAPIKeyLine blocked waiting for EOF after newline")
	}
	_ = writer.Close()
}

func TestReadAPIKeyLinePartialLineAtEOF(t *testing.T) {
	key, err := readAPIKeyLine(strings.NewReader("partial-test-key"))
	if err != nil {
		t.Fatalf("readAPIKeyLine: %v", err)
	}
	if key != "partial-test-key" {
		t.Fatalf("expected partial line, got %q", key)
	}
}

func TestReadAPIKeyLineEmptyInput(t *testing.T) {
	for _, input := range []string{"", "\n", "  \r\n"} {
		key, err := readAPIKeyLine(strings.NewReader(input))
		if err != nil {
			t.Fatalf("readAPIKeyLine(%q): %v", input, err)
		}
		if key != "" {
			t.Fatalf("readAPIKeyLine(%q): expected empty key, got %q", input, key)
		}
	}
}

func TestReadAPIKeyLineTrimsWhitespaceAndCRLF(t *testing.T) {
	key, err := readAPIKeyLine(strings.NewReader("  test-key \r\n"))
	if err != nil {
		t.Fatalf("readAPIKeyLine: %v", err)
	}
	if key != "test-key" {
		t.Fatalf("expected trimmed key, got %q", key)
	}
}

func TestReadAPIKeyLineMaxLength(t *testing.T) {
	exact := strings.Repeat("a", maxAPIKeyBytes)
	key, err := readAPIKeyLine(strings.NewReader(exact + "\n"))
	if err != nil {
		t.Fatalf("key of exactly %d bytes rejected: %v", maxAPIKeyBytes, err)
	}
	if key != exact {
		t.Fatalf("expected %d-byte key, got %d bytes", maxAPIKeyBytes, len(key))
	}

	overlong := strings.Repeat("a", maxAPIKeyBytes+1) + "\n"
	if _, err := readAPIKeyLine(strings.NewReader(overlong)); err == nil {
		t.Fatalf("expected error for key longer than %d bytes", maxAPIKeyBytes)
	}

	// Endless input without a newline must error, not allocate forever.
	endless := strings.Repeat("a", maxAPIKeyBytes*4)
	if _, err := readAPIKeyLine(strings.NewReader(endless)); err == nil {
		t.Fatal("expected error for overlong input without newline")
	}
}
