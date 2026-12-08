package coolify

import (
	"reflect"
	"testing"
)

func TestContainerKey(t *testing.T) {
	cases := []struct{ name, key, uuid string }{
		{"a1rwyyxk4rby396m4ooq4ubu-143303502430", "a1rwyyxk4rby396m4ooq4ubu", "a1rwyyxk4rby396m4ooq4ubu"},
		{"airflow-scheduler-rtb37u69bbkepzukr9vclrd7-123344967269", "airflow-scheduler-rtb37u69bbkepzukr9vclrd7", "rtb37u69bbkepzukr9vclrd7"},
		{"airflow-scheduler-rtb37u69bbkepzukr9vclrd7-20261013T214301", "airflow-scheduler-rtb37u69bbkepzukr9vclrd7", "rtb37u69bbkepzukr9vclrd7"},
		{"flower-rtb37u69bbkepzukr9vclrd7-20261013t214301", "flower-rtb37u69bbkepzukr9vclrd7", "rtb37u69bbkepzukr9vclrd7"},
		{"keycloak-rsul83d5es2xd6dxdvup5d98", "keycloak-rsul83d5es2xd6dxdvup5d98", "rsul83d5es2xd6dxdvup5d98"},
		{"zwkg80s48g4gogko44o8gg4g", "zwkg80s48g4gogko44o8gg4g", "zwkg80s48g4gogko44o8gg4g"},
		{"uvhib9msgy3z86l3ujdt20s9-proxy", "uvhib9msgy3z86l3ujdt20s9-proxy", "uvhib9msgy3z86l3ujdt20s9"},
		{"sead_mrea-db.1.881ppi27hh9nfzfjl9dhjpze3", "sead_mrea-db.1", ""},
		{"easypanel-traefik.1.jmekntcm1fpr4ah8ux5tzx7sn", "easypanel-traefik.1", ""},
		// A pull request's preview: its own row, the application's uuid.
		{"49g6tahejkn8m8khcsoe3ghu-pr-7", "49g6tahejkn8m8khcsoe3ghu-pr-7", "49g6tahejkn8m8khcsoe3ghu"},
		{"web-rtb37u69bbkepzukr9vclrd7-pr-12", "web-rtb37u69bbkepzukr9vclrd7-pr-12", "rtb37u69bbkepzukr9vclrd7"},
		{"coolify-proxy", "coolify-proxy", ""},
		{"postgres-15", "postgres-15", ""},
	}
	for _, c := range cases {
		if k, u := ContainerKey(c.name); k != c.key || u != c.uuid {
			t.Errorf("ContainerKey(%q) = %q, %q; want %q, %q", c.name, k, u, c.key, c.uuid)
		}
	}
}

func TestPreviewID(t *testing.T) {
	for key, want := range map[string]string{
		"49g6tahejkn8m8khcsoe3ghu-pr-7":      "7",
		"web-rtb37u69bbkepzukr9vclrd7-pr-12": "12",
		"49g6tahejkn8m8khcsoe3ghu":           "",
		"app-pr-7":                           "", // no resource uuid: not Coolify's
		"pr-7":                               "",
	} {
		if got := PreviewID(key); got != want {
			t.Errorf("PreviewID(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestPreviewDomains(t *testing.T) {
	app := func(tpl string, fqdns ...string) Resource { return Resource{PreviewTemplate: tpl, FQDNs: fqdns} }
	for name, c := range map[string]struct {
		r    Resource
		want []string
	}{
		// Gestor - App - V2: a fixed sslip.io name, whatever its two fqdns.
		"literal template": {app("{{pr_id}}.gestor.10.0.122.83.sslip.io", "https://gestor.pi.gov.br,https://gestor.sead.pi.gov.br"),
			[]string{"7.gestor.10.0.122.83.sslip.io"}},
		"default template": {app("", "https://App.x.gov.br/api"), []string{"7.app.x.gov.br"}},
		"one per fqdn":     {app("pr{{pr_id}}-{{domain}}", "https://a.x,http://b.x:8080"), []string{"pr7-a.x", "pr7-b.x"}},
		"no fqdn":          {app("{{pr_id}}.{{domain}}"), nil},
		"random part":      {app("{{random}}.{{domain}}", "https://a.x"), nil},
	} {
		if got := c.r.PreviewDomains("7"); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: PreviewDomains = %q, want %q", name, got, c.want)
		}
	}
}

func TestSanitizeRepoURL(t *testing.T) {
	cases := map[string]string{
		"https://gitlab+deploy-token-12:gldt-SECRET@gitlab.example.com/g/r.git": "https://gitlab.example.com/g/r.git",
		"https://gitlab.ati.pi.gov.br/seadpi/x.git":                             "https://gitlab.ati.pi.gov.br/seadpi/x.git",
		"git@gitlab.example.com:g/r.git":                                        "git@gitlab.example.com:g/r.git",
		"https://user:p%zz@host/r":                                              "https://host/r",
		"":                                                                      "",
	}
	for in, want := range cases {
		if got := SanitizeRepoURL(in); got != want {
			t.Errorf("SanitizeRepoURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResourcesResolvesEnvironmentAndMembers(t *testing.T) {
	apps := []Application{{UUID: "a", Name: "API", EnvironmentID: 7, FQDN: "https://api.x,http://b.y:8080/p",
		GitRepository: "https://u:t@h/r.git"}}
	apps[0].Destination.Server = ServerRef{UUID: "s1", IP: masterIP}
	svcs := []Service{{UUID: "svcuuid", Name: "gateway", EnvironmentID: 8}}
	svcs[0].Applications = append(svcs[0].Applications, struct {
		Name string `json:"name"`
		FQDN string `json:"fqdn"`
	}{"apisix", "http://gw.x"})
	projects := []Project{{Name: "Gestor", Environments: []Environment{{ID: 7, Name: "production"}}},
		{Name: "API Gateway", Environments: []Environment{{ID: 8, Name: "production"}}}}
	rs := Resources(apps, svcs, nil, projects, "10.0.0.1")
	if len(rs) != 2 {
		t.Fatalf("len = %d", len(rs))
	}
	a := rs[0]
	if a.Project != "Gestor" || a.Environment != "production" || a.GitRepository != "https://h/r.git" || a.Server.IP != "10.0.0.1" {
		t.Errorf("app = %+v", a)
	}
	if h := a.Hosts(); len(h) != 2 || h[0] != "api.x" || h[1] != "b.y" {
		t.Errorf("hosts = %v", h)
	}
	if s := rs[1]; s.Project != "API Gateway" || len(s.Members) != 1 || s.Members[0] != "apisix-svcuuid" {
		t.Errorf("service = %+v", s)
	}
}

func TestIsPlaceholderRepo(t *testing.T) {
	for repo, want := range map[string]bool{
		"coollabsio/coolify":                            true,
		"https://github.com/coollabsio/coolify.git":     true,
		"git@github.com:coollabsio/coolify.git":         true,
		"https://github.com/CoolLabsIO/coolify/":        true,
		"https://gitlab.ati.pi.gov.br/sead/app.git":     false,
		"git@gitlab.ati.pi.gov.br:sead/coolify.git":     false,
		"https://github.com/someone/coollabsio-coolify": false,
		"": false,
	} {
		if got := isPlaceholderRepo(repo); got != want {
			t.Errorf("isPlaceholderRepo(%q) = %v, want %v", repo, got, want)
		}
	}
	// An image-deployed app comes out with no repo and no branch.
	rs := Resources([]Application{{UUID: "u", Name: "wiki", GitRepository: "coollabsio/coolify", GitBranch: "main"}}, nil, nil, nil, "")
	if rs[0].GitRepository != "" || rs[0].GitBranch != "" {
		t.Fatalf("placeholder kept: %+v", rs[0])
	}
}
