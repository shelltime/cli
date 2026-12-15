package stloader

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNewLoader(t *testing.T) {
	l := NewLoader(LoaderConfig{})

	if l == nil {
		t.Fatal("NewLoader returned nil")
	}

	// Check defaults
	if len(l.config.Symbols) != len(DefaultSymbols) {
		t.Errorf("Expected %d symbols, got %d", len(DefaultSymbols), len(l.config.Symbols))
	}
	if l.config.SpinInterval != DefaultSpinInterval {
		t.Errorf("Expected SpinInterval %v, got %v", DefaultSpinInterval, l.config.SpinInterval)
	}
	if l.config.ShineInterval != DefaultShineInterval {
		t.Errorf("Expected ShineInterval %v, got %v", DefaultShineInterval, l.config.ShineInterval)
	}
	if l.config.Writer == nil {
		t.Error("Expected Writer to be set")
	}
	if l.config.HideCursor == nil || !*l.config.HideCursor {
		t.Error("Expected HideCursor to be true by default")
	}
}

func TestNewLoaderWithHideCursorFalse(t *testing.T) {
	hideCursor := false
	l := NewLoader(LoaderConfig{
		HideCursor: &hideCursor,
	})

	if l.config.HideCursor == nil {
		t.Fatal("Expected HideCursor to be set")
	}
	if *l.config.HideCursor != false {
		t.Error("Expected HideCursor to be false when explicitly set")
	}
}

func TestNewLoaderWithText(t *testing.T) {
	text := "Loading..."
	l := NewLoaderWithText(text)

	if l == nil {
		t.Fatal("NewLoaderWithText returned nil")
	}
	if l.config.Text != text {
		t.Errorf("Expected text %q, got %q", text, l.config.Text)
	}
}

func TestLoaderStartStop(t *testing.T) {
	var buf bytes.Buffer
	l := NewLoader(LoaderConfig{
		Writer:       &buf,
		Text:         "Test",
		SpinInterval: 20 * time.Millisecond,
	})

	l.Start()
	time.Sleep(100 * time.Millisecond)
	l.Stop()

	output := buf.String()
	// Should contain at least one spinner symbol
	found := false
	for _, sym := range DefaultSymbols {
		if strings.Contains(output, sym) {
			found = true
			break
		}
	}
	if !found {
		t.Error("Expected output to contain at least one spinner symbol")
	}

	// Should contain the text
	if !strings.Contains(output, "Test") {
		t.Error("Expected output to contain the text 'Test'")
	}
}

func TestLoaderDoubleStart(t *testing.T) {
	var buf bytes.Buffer
	l := NewLoader(LoaderConfig{
		Writer: &buf,
	})

	// Should not panic when starting twice
	l.Start()
	l.Start() // Second start should be ignored
	time.Sleep(50 * time.Millisecond)
	l.Stop()
}

func TestLoaderDoubleStop(t *testing.T) {
	var buf bytes.Buffer
	l := NewLoader(LoaderConfig{
		Writer: &buf,
	})

	l.Start()
	time.Sleep(50 * time.Millisecond)

	// Should not panic when stopping twice
	l.Stop()
	l.Stop() // Second stop should be ignored
}

func TestLoaderStopWithoutStart(t *testing.T) {
	var buf bytes.Buffer
	l := NewLoader(LoaderConfig{
		Writer: &buf,
	})

	// Should not panic when stopping without starting
	l.Stop()
}

func TestLoaderUpdateText(t *testing.T) {
	var buf bytes.Buffer
	l := NewLoader(LoaderConfig{
		Writer:       &buf,
		Text:         "Initial",
		SpinInterval: 20 * time.Millisecond,
	})

	l.Start()
	time.Sleep(100 * time.Millisecond)

	l.UpdateText("Updated")
	time.Sleep(100 * time.Millisecond)

	l.Stop()

	output := buf.String()
	if !strings.Contains(output, "Initial") {
		t.Error("Expected output to contain 'Initial'")
	}
	if !strings.Contains(output, "Updated") {
		t.Error("Expected output to contain 'Updated'")
	}
}

func TestLoaderShiningEffect(t *testing.T) {
	var buf bytes.Buffer
	l := NewLoader(LoaderConfig{
		Writer:        &buf,
		Text:          "Test",
		EnableShining: true,
		BaseColor:     RGB{R: 100, G: 150, B: 200},
		ShineInterval: 10 * time.Millisecond,
	})

	l.Start()
	time.Sleep(100 * time.Millisecond)
	l.Stop()

	output := buf.String()
	// Should contain ANSI color codes
	if !strings.Contains(output, "\033[38;2;") {
		t.Error("Expected output to contain ANSI 24-bit color codes")
	}
}

func TestLightenColor(t *testing.T) {
	tests := []struct {
		name     string
		input    RGB
		expected RGB
	}{
		{
			name:     "normal color",
			input:    RGB{R: 100, G: 100, B: 100},
			expected: RGB{R: 151, G: 151, B: 151},
		},
		{
			name:     "near max color",
			input:    RGB{R: 220, G: 220, B: 220},
			expected: RGB{R: 255, G: 255, B: 255}, // Should cap at 255
		},
		{
			name:     "zero color",
			input:    RGB{R: 0, G: 0, B: 0},
			expected: RGB{R: 51, G: 51, B: 51},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := lightenColor(tt.input)
			if result != tt.expected {
				t.Errorf("lightenColor(%v) = %v, expected %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestColorize(t *testing.T) {
	result := colorize("X", RGB{R: 255, G: 128, B: 64})
	expected := "\033[38;2;255;128;64mX"

	if result != expected {
		t.Errorf("colorize('X', RGB{255, 128, 64}) = %q, expected %q", result, expected)
	}
}

func TestLoaderCustomSymbols(t *testing.T) {
	var buf bytes.Buffer
	customSymbols := []string{"a", "b", "c"}
	l := NewLoader(LoaderConfig{
		Writer:       &buf,
		Symbols:      customSymbols,
		SpinInterval: 20 * time.Millisecond,
	})

	l.Start()
	time.Sleep(100 * time.Millisecond)
	l.Stop()

	output := buf.String()
	// Should contain at least one custom symbol
	found := false
	for _, sym := range customSymbols {
		if strings.Contains(output, sym) {
			found = true
			break
		}
	}
	if !found {
		t.Error("Expected output to contain at least one custom symbol")
	}
}

func TestLoaderNoText(t *testing.T) {
	var buf bytes.Buffer
	l := NewLoader(LoaderConfig{
		Writer:       &buf,
		SpinInterval: 20 * time.Millisecond,
	})

	l.Start()
	time.Sleep(100 * time.Millisecond)
	l.Stop()

	// Should still work without text
	output := buf.String()
	found := false
	for _, sym := range DefaultSymbols {
		if strings.Contains(output, sym) {
			found = true
			break
		}
	}
	if !found {
		t.Error("Expected output to contain at least one spinner symbol")
	}
}

func TestLoaderPlainPrintsEachTextOnce(t *testing.T) {
	var frames, lines bytes.Buffer
	plain := true
	l := NewLoader(LoaderConfig{
		Writer:        &frames,
		PlainWriter:   &lines,
		Plain:         &plain,
		Text:          "Waiting for authentication...",
		EnableShining: true,
		SpinInterval:  5 * time.Millisecond,
		ShineInterval: 1 * time.Millisecond,
	})

	l.Start()
	time.Sleep(50 * time.Millisecond)
	l.UpdateText("Waiting for authentication...")
	l.UpdateText("Querying AI...")
	time.Sleep(20 * time.Millisecond)
	l.Stop()
	l.UpdateText("after stop")

	if frames.Len() != 0 {
		t.Errorf("plain mode wrote to Writer: %q", frames.String())
	}
	want := "Waiting for authentication...\nQuerying AI...\n"
	if lines.String() != want {
		t.Errorf("plain output = %q, want %q", lines.String(), want)
	}
}

func TestLoaderPlainWithoutTextPrintsNothing(t *testing.T) {
	var lines bytes.Buffer
	plain := true
	l := NewLoader(LoaderConfig{Writer: &bytes.Buffer{}, PlainWriter: &lines, Plain: &plain})
	l.Start()
	l.Stop()
	if lines.Len() != 0 {
		t.Errorf("expected no output, got %q", lines.String())
	}
}

func TestLoaderPlainWhenWriterIsNotATerminal(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	var lines bytes.Buffer
	l := NewLoader(LoaderConfig{
		Writer:       w,
		PlainWriter:  &lines,
		Text:         "Searching commands...",
		SpinInterval: 5 * time.Millisecond,
	})
	if !l.plain {
		t.Fatal("a pipe should make the loader plain")
	}
	l.Start()
	time.Sleep(30 * time.Millisecond)
	l.Stop()
	w.Close()

	piped, _ := io.ReadAll(r)
	if len(piped) != 0 {
		t.Errorf("plain mode wrote frames or escape codes to the pipe: %q", piped)
	}
	if lines.String() != "Searching commands...\n" {
		t.Errorf("plain output = %q", lines.String())
	}
}

func TestLoaderAnimatesOnATerminal(t *testing.T) {
	orig := isTerminal
	isTerminal = func(io.Writer) bool { return true }
	defer func() { isTerminal = orig }()

	if l := NewLoader(LoaderConfig{Writer: os.Stdout}); l.plain {
		t.Error("a terminal should keep the animation")
	}
}

func TestLoaderBufferWriterKeepsAnimation(t *testing.T) {
	if l := NewLoader(LoaderConfig{Writer: &bytes.Buffer{}}); l.plain {
		t.Error("a writer that isn't a file should keep the animation")
	}
}

// blockingWriter blocks every write until release is closed.
type blockingWriter struct {
	entered chan struct{}
	release chan struct{}
}

func (w *blockingWriter) Write(p []byte) (int, error) {
	select {
	case w.entered <- struct{}{}:
	default:
	}
	<-w.release
	return len(p), nil
}

func TestLoaderPlainStopDoesNotWaitForAStalledWriter(t *testing.T) {
	w := &blockingWriter{entered: make(chan struct{}, 1), release: make(chan struct{})}
	defer close(w.release)
	plain := true
	l := NewLoader(LoaderConfig{Writer: &bytes.Buffer{}, PlainWriter: w, Plain: &plain, Text: "Waiting..."})

	go l.Start()
	<-w.entered

	stopped := make(chan struct{})
	go func() {
		l.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("Stop waited for a write to the plain writer")
	}
}

func TestLoaderPlainConcurrentUpdatesDoNotRace(t *testing.T) {
	var lines bytes.Buffer
	plain := true
	l := NewLoader(LoaderConfig{Writer: &bytes.Buffer{}, PlainWriter: &lines, Plain: &plain, Text: "start"})
	l.Start()
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func(i int) {
			for j := 0; j < 50; j++ {
				l.UpdateText(strings.Repeat("x", i+1))
			}
			done <- struct{}{}
		}(i)
	}
	for i := 0; i < 8; i++ {
		<-done
	}
	l.Stop()
	for _, line := range strings.Split(strings.TrimSuffix(lines.String(), "\n"), "\n") {
		if line != "start" && strings.Trim(line, "x") != "" {
			t.Fatalf("interleaved line %q", line)
		}
	}
}
