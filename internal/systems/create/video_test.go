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

func TestVideoRoutingInputs(t *testing.T) {
	for _, tier := range []string{"cost", "balanced", "performance"} {
		v := map[string]any{"model": "smart-" + tier, "routingTier": tier, "prompt": "demo", "resolution": "720P", "ratio": "9:16", "duration": float64(5), "audio": true, "useModelAudio": true}
		if err := ValidateVideoInput(v); err != nil {
			t.Fatal(err)
		}
		for key, value := range map[string]any{"routingTier": "quality", "duration": float64(-1), "useModelAudio": false, "audio": false, "model": "fixture"} {
			old := v[key]
			v[key] = value
			if ValidateVideoInput(v) == nil {
				t.Fatal(v)
			}
			v[key] = old
		}
		delete(v, "useModelAudio")
		v["audio"] = false
		v["model"] = "smart-unknown"
		if ValidateVideoInput(v) == nil {
			t.Fatal(v)
		}
		v["model"] = "fixture"
		if err := ValidateVideoInput(v); err != nil {
			t.Fatal(err)
		}
	}
}
