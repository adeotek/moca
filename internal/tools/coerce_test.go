package tools

import "testing"

type shellArgs struct {
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

type readArgsForCoerce struct {
	Path   string `json:"path"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

type editArgsForCoerce struct {
	Path       string `json:"path"`
	OldString  string `json:"old_string"`
	NewString  string `json:"new_string"`
	ReplaceAll bool   `json:"replace_all"`
}

func TestDecodeCoercesStringIntAndBool(t *testing.T) {
	var sh shellArgs
	if r := decode([]byte(`{"command":"ls","timeout":"120"}`), &sh); r != nil {
		t.Fatalf("shell decode: %s", r.Content)
	}
	if sh.Command != "ls" || sh.Timeout != 120 {
		t.Fatalf("shell args = %+v", sh)
	}
	var rd readArgsForCoerce
	if r := decode([]byte(`{"path":"a","offset":"10","limit":"50"}`), &rd); r != nil {
		t.Fatalf("read decode: %s", r.Content)
	}
	if rd.Path != "a" || rd.Offset != 10 || rd.Limit != 50 {
		t.Fatalf("read args = %+v", rd)
	}
	var ed editArgsForCoerce
	if r := decode([]byte(`{"path":"a","old_string":"x","new_string":"y","replace_all":"true"}`), &ed); r != nil {
		t.Fatalf("edit decode: %s", r.Content)
	}
	if !ed.ReplaceAll || ed.Path != "a" || ed.OldString != "x" || ed.NewString != "y" {
		t.Fatalf("edit args = %+v", ed)
	}
	var edFalse editArgsForCoerce
	if r := decode([]byte(`{"path":"a","old_string":"x","new_string":"y","replace_all":"False"}`), &edFalse); r != nil || edFalse.ReplaceAll {
		t.Fatalf("False bool = %+v / %v", edFalse, r)
	}
}

func TestDecodeStillRejectsUnknownFields(t *testing.T) {
	var sh shellArgs
	r := decode([]byte(`{"command":"ls","timeout":"120","extra":1}`), &sh)
	if r == nil || r.Content == "" {
		t.Fatal("an unknown field must still be rejected")
	}
}

func TestDecodeStillRejectsAmbiguousStrings(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
	}{
		{"timeout float string", `{"command":"ls","timeout":"12.5"}`},
		{"timeout text", `{"command":"ls","timeout":"abc"}`},
		{"timeout empty", `{"command":"ls","timeout":""}`},
	} {
		var sh shellArgs
		if r := decode([]byte(tc.in), &sh); r == nil {
			t.Fatalf("%s: %s was accepted", tc.name, tc.in)
		}
	}
	var ed editArgsForCoerce
	if r := decode([]byte(`{"path":"a","old_string":"x","new_string":"y","replace_all":"yes"}`), &ed); r == nil {
		t.Fatal("yes must not coerce to a bool")
	}
	var rd readArgsForCoerce
	if r := decode([]byte(`{"path":"a","offset":"10.0"}`), &rd); r == nil {
		t.Fatal("10.0 must not coerce to an int")
	}
}
