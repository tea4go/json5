package json5

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

type testAnswer int

func (testAnswer) MarshalJSON() ([]byte, error) { return []byte("42"), nil }

type textKey struct{ K string }

func (t *textKey) MarshalText() ([]byte, error) { return []byte(t.K), nil }

type encodeAddress struct {
	City string `json:"city"`
}

type encodePerson struct {
	Name   string  `json:"name"`
	Age    int     `json:"age,omitempty"`
	Secret string  `json:"-"`
	Rate   float64 `json:"rate,string"`
	Count  int     `json:"count,string"`
	OK     bool    `json:"ok,string"`
	encodeAddress
	Tags []string       `json:"tags"`
	Meta map[string]int `json:"meta"`
}

func TestMarshalScalars(t *testing.T) {
	tests := []struct {
		in   interface{}
		want string
	}{
		{nil, "null"},
		{true, "true"},
		{false, "false"},
		{42, "42"},
		{int64(-7), "-7"},
		{uint8(255), "255"},
		{3.5, "3.5"},
		{float32(0.5), "0.5"},
		{math.NaN(), "NaN"},
		{math.Inf(1), "Infinity"},
		{math.Inf(-1), "-Infinity"},
		{1e21, "1e+21"},
		{1e-7, "1e-7"},
		{100000.0, "100000"},
	}
	for _, tt := range tests {
		got, err := Marshal(tt.in)
		if err != nil {
			t.Fatalf("Marshal(%v) error = %v", tt.in, err)
		}
		if string(got) != tt.want {
			t.Fatalf("Marshal(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestMarshalStrings(t *testing.T) {
	tests := []struct {
		in   string
		opts MarshalOptions
		want string
	}{
		{"hello", MarshalOptions{}, `"hello"`},
		{"it's", MarshalOptions{}, `"it's"`},
		{`say "hi"`, MarshalOptions{}, `'say "hi"'`},
		{"a\\b", MarshalOptions{}, `"a\\b"`},
		{"line\nbreak", MarshalOptions{}, `"line\nbreak"`},
		{"\u2028", MarshalOptions{}, "\"\\u2028\""},
		{string([]byte{0xff}), MarshalOptions{}, "\"�\""},
		{"plain", MarshalOptions{Backticks: true}, "`plain`"},
		{"with ` tick", MarshalOptions{Backticks: true}, "\"with ` tick\""},
	}
	for _, tt := range tests {
		got, err := MarshalWithOptions(tt.in, tt.opts)
		if err != nil {
			t.Fatalf("MarshalWithOptions(%q) error = %v", tt.in, err)
		}
		if string(got) != tt.want {
			t.Fatalf("MarshalWithOptions(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestMarshalStruct(t *testing.T) {
	p := encodePerson{
		Name:          "Ada",
		Rate:          1.5,
		Count:         7,
		OK:            true,
		encodeAddress: encodeAddress{City: "Paris"},
		Tags:          []string{"go"},
		Meta:          map[string]int{"b": 2, "a": 1},
	}
	got, err := Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	want := `{name:"Ada",rate:"1.5",count:"7",ok:"true",city:"Paris",tags:["go"],meta:{a:1,b:2}}`
	if string(got) != want {
		t.Fatalf("Marshal = %q, want %q", got, want)
	}
}

func TestMarshalStructStringOption(t *testing.T) {
	type S struct {
		Text string  `json:"text,string"`
		Num  int     `json:"num,string"`
		Flag bool    `json:"flag,string"`
		Rate float64 `json:"rate,string"`
	}
	got, err := Marshal(S{Text: "x", Num: 3, Flag: true, Rate: 2.5})
	if err != nil {
		t.Fatal(err)
	}
	want := `{text:"\"x\"",num:"3",flag:"true",rate:"2.5"}`
	if string(got) != want {
		t.Fatalf("Marshal = %q, want %q", got, want)
	}

	got, err = Marshal(S{Rate: math.NaN()})
	if err == nil {
		t.Fatalf("Marshal(NaN ,string) = %q, want error", got)
	}
}

func TestMarshalNilAndEmptyContainers(t *testing.T) {
	type withNil struct {
		Slice []int          `json:"slice"`
		Map   map[string]int `json:"map"`
		Ptr   *int           `json:"ptr"`
	}
	got, err := Marshal(withNil{})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{slice:null,map:null,ptr:null}`; string(got) != want {
		t.Fatalf("Marshal = %q, want %q", got, want)
	}

	got, err = Marshal(withNil{Slice: []int{}, Map: map[string]int{}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{slice:[],map:{},ptr:null}`; string(got) != want {
		t.Fatalf("Marshal = %q, want %q", got, want)
	}

	if got, _ := Marshal(struct{}{}); string(got) != "{}" {
		t.Fatalf("empty struct = %q", got)
	}
}

type encodeNode struct {
	Next *encodeNode `json:"next"`
}

func TestMarshalCycle(t *testing.T) {
	n := &encodeNode{}
	n.Next = n
	if _, err := Marshal(n); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("Marshal(cycle) error = %v, want cycle error", err)
	}

	m := map[string]interface{}{}
	m["self"] = m
	if _, err := Marshal(m); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("Marshal(map cycle) error = %v, want cycle error", err)
	}

	s := []interface{}{nil}
	s[0] = s
	if _, err := Marshal(s); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("Marshal(slice cycle) error = %v, want cycle error", err)
	}

	shared := &encodeNode{}
	got, err := Marshal([]*encodeNode{shared, shared})
	if err != nil {
		t.Fatalf("shared pointer should be allowed: %v", err)
	}
	if want := `[{next:null},{next:null}]`; string(got) != want {
		t.Fatalf("shared pointer = %q, want %q", got, want)
	}
}

func TestMarshalMarshaler(t *testing.T) {
	if got, err := Marshal(testAnswer(0)); err != nil || string(got) != "42" {
		t.Fatalf("Marshal(Marshaler) = %q, %v", got, err)
	}
	var nilAnswer *testAnswer
	if got, err := Marshal(nilAnswer); err != nil || string(got) != "null" {
		t.Fatalf("Marshal(nil Marshaler) = %q, %v", got, err)
	}

	ts := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	got, err := Marshal(map[string]time.Time{"t": ts})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{t:"2020-01-02T03:04:05Z"}`; string(got) != want {
		t.Fatalf("Marshal(time.Time) = %q, want %q", got, want)
	}
}

func TestMarshalNumberAndRawMessage(t *testing.T) {
	for _, in := range []Number{"0x2A", "1.20", "Infinity", "-0.5"} {
		got, err := Marshal(in)
		if err != nil {
			t.Fatalf("Marshal(Number(%q)) error = %v", in, err)
		}
		if string(got) != string(in) {
			t.Fatalf("Marshal(Number(%q)) = %q", in, got)
		}
	}
	if _, err := Marshal(Number("abc")); err == nil {
		t.Fatal("Marshal(invalid Number) error = nil")
	}

	if got, err := Marshal(RawMessage(`{a:1}`)); err != nil || string(got) != `{a:1}` {
		t.Fatalf("Marshal(RawMessage) = %q, %v", got, err)
	}
	if got, err := Marshal(RawMessage(nil)); err != nil || string(got) != "null" {
		t.Fatalf("Marshal(nil RawMessage) = %q, %v", got, err)
	}
	if _, err := Marshal(RawMessage(`{a:}`)); err == nil {
		t.Fatal("Marshal(invalid RawMessage) error = nil")
	}
}

func TestMarshalBytesAndMaps(t *testing.T) {
	if got, err := Marshal([]byte("hi")); err != nil || string(got) != `"aGk="` {
		t.Fatalf("Marshal([]byte) = %q, %v", got, err)
	}

	got, err := Marshal(map[string]int{"b": 2, "a": 1})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{a:1,b:2}` {
		t.Fatalf("sorted map = %q", got)
	}

	textMap := map[textKey]int{{K: "b"}: 2, {K: "a"}: 1}
	got, err = Marshal(textMap)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{a:1,b:2}` {
		t.Fatalf("TextMarshaler map = %q", got)
	}

	keys := map[string]int{"a-b": 1, "名字": 2, "$x": 3}
	got, err = Marshal(keys)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{$x:3,"a-b":1,名字:2}`; string(got) != want {
		t.Fatalf("key quoting = %q, want %q", got, want)
	}
}

func TestMarshalIndent(t *testing.T) {
	v := map[string]interface{}{
		"a": 1,
		"b": []int{2, 3},
	}
	got, err := MarshalIndent(v, "  ")
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  a: 1,\n  b: [\n    2,\n    3,\n  ],\n}"
	if string(got) != want {
		t.Fatalf("MarshalIndent = %q, want %q", got, want)
	}

	got, err = MarshalIndent(struct{}{}, "\t")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "{}" {
		t.Fatalf("MarshalIndent(empty) = %q", got)
	}
}

func TestMarshalRoundTrip(t *testing.T) {
	type payload struct {
		Name  string   `json:"name"`
		Count int      `json:"count"`
		Tags  []string `json:"tags"`
	}
	in := payload{Name: "x", Count: 2, Tags: []string{"a", "b"}}
	data, err := Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out payload
	if err := Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip = %#v, want %#v", out, in)
	}
}

func TestMarshalUnsupported(t *testing.T) {
	if _, err := Marshal(make(chan int)); err == nil {
		t.Fatal("Marshal(chan) error = nil")
	}
}
