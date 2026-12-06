package config

import "testing"

func TestCreateDoesNotInheritRetiredConfig(t *testing.T) {
	c := Config{Schema: 1, Environments: map[string]map[string]System{"testing": {"idea": {Origin: "http://localhost:3459", Organization: "old-org"}}}}
	if _, err := Resolve(c, "testing", "create"); err == nil {
		t.Fatal("old config inherited")
	}
	if _, err := Resolve(c, "testing", "idea"); err == nil {
		t.Fatal("retired identifier accepted")
	}
	c.Environments["testing"]["create"] = System{Origin: "http://localhost:4567", Organization: "new-org"}
	got, err := Resolve(c, "testing", "create")
	if err != nil || got.Organization != "new-org" || got.Origin != "http://localhost:4567" {
		t.Fatal(got, err)
	}
}
