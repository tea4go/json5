package json5

import (
	"os"
	"path/filepath"
	"testing"
)

func formatString(t *testing.T, src string, opts *FormatOptions) string {
	t.Helper()
	got, err := Format([]byte(src), opts)
	if err != nil {
		t.Fatalf("Format(%q) error = %v", src, err)
	}
	return string(got)
}

func TestFormatPrettyPreservesComments(t *testing.T) {
	src := "{\n// lead\na: 1, // trail\nb: [1,2,], /* after b */\n}\n"
	want := "{\n  // lead\n  a: 1, // trail\n  b: [\n    1,\n    2\n  ] /* after b */\n}"
	if got := formatString(t, src, nil); got != want {
		t.Fatalf("Format = %q, want %q", got, want)
	}
}

func TestFormatPreservesLiterals(t *testing.T) {
	src := "{a: 'single', \"quoted key\": 0x2A, b: `raw`, c: .5, d: +1, e: 1., }"
	want := "{a:'single',\"quoted key\":0x2A,b:`raw`,c:.5,d:+1,e:1.}"
	if got := formatString(t, src, &FormatOptions{}); got != want {
		t.Fatalf("Format = %q, want %q", got, want)
	}
}

func TestFormatDropsTrailingCommas(t *testing.T) {
	if got := formatString(t, "[1,2,]", &FormatOptions{}); got != "[1,2]" {
		t.Fatalf("Format = %q", got)
	}
	if got := formatString(t, "{a:1,}", &FormatOptions{}); got != "{a:1}" {
		t.Fatalf("Format = %q", got)
	}
}

func TestFormatEmptyContainers(t *testing.T) {
	if got := formatString(t, "{ }", nil); got != "{}" {
		t.Fatalf("Format = %q", got)
	}
	if got := formatString(t, "[ ]", nil); got != "[]" {
		t.Fatalf("Format = %q", got)
	}
}

func TestFormatCompactAndIndentChar(t *testing.T) {
	if got := formatString(t, "{ a : 1 , b : [ 2 , 3 ] }", &FormatOptions{}); got != "{a:1,b:[2,3]}" {
		t.Fatalf("compact Format = %q", got)
	}
	got := formatString(t, "{a:1}", &FormatOptions{IndentWidth: 1, IndentChar: '\t'})
	if want := "{\n\ta: 1\n}"; got != want {
		t.Fatalf("tab Format = %q, want %q", got, want)
	}
}

func TestFormatWhitespaceVariants(t *testing.T) {
	src := string([]byte{0xEF, 0xBB, 0xBF}) + "{ a: 1}"
	if got := formatString(t, src, &FormatOptions{}); got != "{a:1}" {
		t.Fatalf("Format = %q", got)
	}
}

func TestFormatLineCommentAtEOF(t *testing.T) {
	if got := formatString(t, "1 // end", nil); got != "1 // end\n" {
		t.Fatalf("Format = %q", got)
	}
	if got := formatString(t, "1 // end", &FormatOptions{}); got != "1 // end\n" {
		t.Fatalf("compact Format = %q", got)
	}
}

func TestFormatIdempotent(t *testing.T) {
	sources := []string{
		"{\n// lead\na: 1, // trail\nb: [1,2,], /* after b */\n}\n",
		"{a: 'single', \"quoted key\": 0x2A, b: `raw`, c: .5, d: +1, e: 1.}",
	}
	for _, src := range sources {
		once := formatString(t, src, nil)
		twice := formatString(t, once, nil)
		if once != twice {
			t.Fatalf("Format not idempotent:\nonce  = %q\ntwice = %q", once, twice)
		}
	}
}

func TestFormatRejectsInvalidInput(t *testing.T) {
	invalid := []string{
		"",
		"   ",
		"/* only comment */",
		"{a:}",
		"{a:1",
		"[1,,2]",
		"[1 2]",
		"{a 1}",
		"{a:1}}",
		"1 2",
		"'abc",
		"`abc",
		`"a` + " " + `b"`,
		"{a:1 /* open",
		"{`a`:1}",
		"tru",
	}
	for _, src := range invalid {
		if got, err := Format([]byte(src), nil); err == nil {
			t.Fatalf("Format(%q) = %q, want error", src, got)
		}
	}
}

func TestFormatFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "in.json5")
	if err := os.WriteFile(path, []byte("{a:1}"), 0o640); err != nil {
		t.Fatal(err)
	}

	got, err := FormatFile(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\n  a: 1\n}"; string(got) != want {
		t.Fatalf("FormatFile = %q, want %q", got, want)
	}

	if err := FormatFileInPlace(path, &FormatOptions{}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{a:1}" {
		t.Fatalf("FormatFileInPlace = %q", data)
	}
}
