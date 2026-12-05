package permalinks

import (
	"net/url"
	"testing"
	"time"

	"github.com/itbm-labs/gopress/models"
)

func TestBuildURLAndMatch(t *testing.T) {
	pub := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	post := models.Post{ID: 42, PostType: "post", Slug: "hello-gopress", PublishedAt: &pub}

	if got := BuildURL(StructurePostName, post, ""); got != "/hello-gopress/" {
		t.Fatalf("postname url = %q", got)
	}
	if got := BuildURL(StructureDayAndName, post, ""); got != "/2026/12/04/hello-gopress/" {
		t.Fatalf("day and name url = %q", got)
	}
	if got := BuildURL(StructureMonthAndName, post, ""); got != "/2026/12/hello-gopress/" {
		t.Fatalf("month and name url = %q", got)
	}
	if got := BuildURL(StructureNumeric, post, ""); got != "/archives/42" {
		t.Fatalf("numeric url = %q", got)
	}
	if got := BuildURL(StructurePlain, post, ""); got != "/?p=42" {
		t.Fatalf("plain url = %q", got)
	}

	product := models.Post{ID: 7, PostType: "product", Slug: "mechanical-keyboard"}
	if got := BuildURL(StructurePostName, product, "shop"); got != "/shop/mechanical-keyboard/" {
		t.Fatalf("cpt url = %q", got)
	}

	m, ok := Match(StructureDayAndName, "/2026/12/04/hello-gopress/", url.Values{}, nil)
	if !ok || m.Slug != "hello-gopress" || m.Year != 2026 || m.Month != 12 || m.Day != 4 {
		t.Fatalf("unexpected day match: %+v ok=%v", m, ok)
	}

	m, ok = Match(StructurePostName, "/shop/mechanical-keyboard/", url.Values{}, map[string]string{"shop": "product"})
	if !ok || m.Kind != "cpt_slug" || m.PostType != "product" || m.Slug != "mechanical-keyboard" {
		t.Fatalf("unexpected cpt match: %+v ok=%v", m, ok)
	}

	m, ok = Match(StructurePlain, "/", url.Values{"p": {"42"}}, nil)
	if !ok || m.Kind != "post_id" || m.PostID != 42 {
		t.Fatalf("unexpected plain match: %+v ok=%v", m, ok)
	}
}

func TestSlugify(t *testing.T) {
	if got := Slugify("  Hello, GoPress 2026!! "); got != "hello-gopress-2026" {
		t.Fatalf("slugify = %q", got)
	}
}
