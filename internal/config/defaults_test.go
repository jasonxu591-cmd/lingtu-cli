package config

import "testing"

func TestIdeaDefaultsNeverPropagateToNonProduction(t *testing.T) {
	c := Config{Schema: 1, Environments: map[string]map[string]System{}}
	s, err := Resolve(c, "production", "create")
	if err != nil || s.Origin != "https://create.ailingtu.cn" {
		t.Fatal(s, err)
	}
	for _, env := range []string{"development", "testing"} {
		if _, err = Resolve(c, env, "create"); err == nil {
			t.Fatal("production default leaked", env)
		}
	}
	c.Environments["production"] = map[string]System{"create": {Origin: "https://override.example"}}
	s, err = Resolve(c, "production", "create")
	if err != nil || s.Origin != "https://override.example" {
		t.Fatal("explicit override lost", s, err)
	}
}
