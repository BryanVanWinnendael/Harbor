package services

import (
	"testing"

	"github.com/BryanVanWinnendael/Harbor/dto"
)

func TestAppContainers(t *testing.T) {
	for _, bad := range []dto.NewApp{{}, {Kind: "postgres", Name: "x"}, {Kind: "nope", Name: "x", Password: "y"}} {
		if _, err := appContainers(bad); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}

	site, err := appContainers(dto.NewApp{Kind: "wordpress", Name: "blog"})
	if err != nil || len(site) != 2 {
		t.Fatal(site, err)
	}
	if db := site[0]; db.name != "blog-db" || db.port != "" {
		t.Errorf("the database must start first and stay internal: %+v", db)
	}
	other, _ := appContainers(dto.NewApp{Kind: "wordpress", Name: "blog"})
	if site[0].env[3] == other[0].env[3] {
		t.Error("two sites got the same database password")
	}
}
