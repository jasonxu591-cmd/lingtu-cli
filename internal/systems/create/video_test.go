package create

import (
	"encoding/json"
	"testing"
)

func TestVideoInputSchemaAndFrameModes(t *testing.T) {
	valid := `{"model":"fixture","prompt":"demo","resolution":"720p","ratio":"9:16","duration":10,"audio":true}`
	parse := func() map[string]any { var v map[string]any; json.Unmarshal([]byte(valid), &v); return v }
	if err := ValidateVideoInput(parse()); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(map[string]any){
		func(v map[string]any) { delete(v, "audio") },
		func(v map[string]any) { v["duration"] = 1.5 },
		func(v map[string]any) { v["duration"] = float64(0) },
		func(v map[string]any) { v["extra"] = "unsupported" },
		func(v map[string]any) { v["referenceVideoFileIds"] = []any{"not-uuid"} },
		func(v map[string]any) { v["mediaIds"] = []any{"a", "b", "c"} },
	} {
		v := parse()
		change(v)
		if ValidateVideoInput(v) == nil {
			t.Fatal("invalid input accepted", v)
		}
	}
	v := parse()
	v["referenceImages"] = true
	v["mediaIds"] = []any{"a", "b", "c"}
	v["duration"] = float64(-1)
	if err := ValidateVideoInput(v); err != nil {
		t.Fatal(err)
	}
}
