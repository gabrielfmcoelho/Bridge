package coolify

import (
	"net/url"
	"regexp"
	"strings"
)

// Resource is one Coolify application, service (compose stack) or database,
// flattened with its project/environment — what the inventory sync stores on
// the Bridge services it matches.
type Resource struct {
	UUID          string
	Type          string // application | service | database
	Name          string
	Project       string
	Environment   string
	GitRepository string // sanitized
	GitBranch     string
	Server        ServerRef
	FQDNs         []string // raw fqdn strings (comma-separated lists allowed)
	// PreviewTemplate is an application's preview_url_template.
	PreviewTemplate string
	// Members are the container names Coolify gives a stack's parts
	// (`<name>-<uuid>`); empty for applications and databases (`<uuid>`).
	Members []string
}

// Resources flattens apps, services and databases, resolving each resource's
// environment_id through the projects' environments. masterHost replaces the
// master server's host.docker.internal IP, like DomainRefs.
func Resources(apps []Application, svcs []Service, dbs []Database, projects []Project, masterHost string) []Resource {
	type pe struct{ project, env string }
	envs := map[int64]pe{}
	for _, p := range projects {
		for _, e := range p.Environments {
			envs[e.ID] = pe{p.Name, e.Name}
		}
	}
	srv := func(s ServerRef) ServerRef {
		if s.IP == masterIP {
			s.IP = masterHost
		}
		return s
	}
	var out []Resource
	for _, a := range apps {
		e := envs[a.EnvironmentID]
		repo, branch := SanitizeRepoURL(a.GitRepository), a.GitBranch
		if isPlaceholderRepo(repo) {
			repo, branch = "", ""
		}
		out = append(out, Resource{UUID: a.UUID, Type: "application", Name: a.Name, Project: e.project, Environment: e.env,
			GitRepository: repo, GitBranch: branch, Server: srv(a.Destination.Server),
			FQDNs: []string{a.FQDN}, PreviewTemplate: a.PreviewURLTemplate})
	}
	for _, s := range svcs {
		e := envs[s.EnvironmentID]
		r := Resource{UUID: s.UUID, Type: "service", Name: s.Name, Project: e.project, Environment: e.env, Server: srv(s.Server)}
		for _, m := range s.Applications {
			r.FQDNs = append(r.FQDNs, m.FQDN)
			r.Members = append(r.Members, m.Name+"-"+s.UUID)
		}
		for _, m := range s.Databases {
			r.Members = append(r.Members, m.Name+"-"+s.UUID)
		}
		out = append(out, r)
	}
	for _, d := range dbs {
		e := envs[d.EnvironmentID]
		out = append(out, Resource{UUID: d.UUID, Type: "database", Name: d.Name, Project: e.project, Environment: e.env,
			Server: srv(d.Destination.Server)})
	}
	return out
}

// Hosts returns the lowercased hostnames of r's fqdns (scheme, port, path dropped).
func (r Resource) Hosts() []string {
	var out []string
	for _, fqdn := range r.FQDNs {
		for _, raw := range strings.Split(fqdn, ",") {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			if !strings.Contains(raw, "://") {
				raw = "http://" + raw
			}
			if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
				out = append(out, strings.ToLower(u.Hostname()))
			}
		}
	}
	return out
}

// PreviewDomains are the names Coolify gives pull request pr's preview of an
// application: its preview_url_template ("{{pr_id}}.{{domain}}" when unset)
// once per fqdn host, {{domain}} being that host. None when a name can't be
// told: {{domain}} with no fqdn, or a {{random}} part.
func (r Resource) PreviewDomains(pr string) []string {
	tpl := strings.TrimSpace(r.PreviewTemplate)
	if tpl == "" {
		tpl = "{{pr_id}}.{{domain}}"
	}
	hosts := r.Hosts()
	if !strings.Contains(tpl, "{{domain}}") {
		hosts = []string{""} // one name whatever the fqdns
	}
	var out []string
	seen := map[string]bool{}
	for _, h := range hosts {
		d := strings.ToLower(strings.NewReplacer("{{pr_id}}", pr, "{{domain}}", h).Replace(tpl))
		if strings.Contains(d, "{{") || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

// SanitizeRepoURL drops credentials from a repository URL
// ("https://gitlab+deploy-token-1:gldt-x@host/g/r.git" → "https://host/g/r.git").
// SCP-style ("git@host:g/r.git") and plain paths come back unchanged.
func SanitizeRepoURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		// Unparseable but may still hold user:pass@ — cut it by hand.
		if i, j := strings.Index(raw, "://"), strings.LastIndex(raw, "@"); i >= 0 && j > i {
			return raw[:i+3] + raw[j+1:]
		}
		return raw
	}
	u.User = nil
	return u.String()
}

// isPlaceholderRepo reports Coolify's default git_repository,
// "coollabsio/coolify" (branch "main"), which an application deployed from a
// Docker image or compose file carries though no repo is involved. Stored as
// is, it reads as the app's source in the UI and to the fix plan's model.
func isPlaceholderRepo(repo string) bool {
	r := strings.ToLower(strings.TrimSpace(repo))
	r = strings.TrimSuffix(strings.TrimRight(r, "/"), ".git")
	return r == "coollabsio/coolify" || strings.HasSuffix(r, "/coollabsio/coolify") || strings.HasSuffix(r, ":coollabsio/coolify")
}

// containerName: optional role prefix, the 24-char resource uuid, then
// either a deploy timestamp — 12 digits, or 20261013T214301 since Coolify 4.4
// (Sentinel lowercases names, hence [tT]) — or a pull request's preview
// ("-pr-7", kept in the key: the preview is a row of its own).
var containerName = regexp.MustCompile(`^(?:(.+)-)?([a-z0-9]{24})(?:-(\d{12}|\d{8}[tT]\d{6})|(-pr-\d+))?$`)

// PreviewID is the pull request number of a preview container's key
// ("<uuid>-pr-7" → "7"), "" for any other key.
func PreviewID(key string) string {
	if m := containerName.FindStringSubmatch(key); m != nil && m[4] != "" {
		return strings.TrimPrefix(m[4], "-pr-")
	}
	return ""
}

// dbProxy: the container Coolify runs to expose a database's public port.
var dbProxy = regexp.MustCompile(`^([a-z0-9]{24})-proxy$`)

// swarmTask: a Docker Swarm task container, "<stack>_<service>.<slot>.<task id>";
// the 25-char task id is new on every redeploy.
var swarmTask = regexp.MustCompile(`^(.+\.[a-z0-9]+)\.[a-z0-9]{25}$`)

// ContainerKey is the stable identity of a Coolify-managed container: its name
// without the deploy timestamp Coolify appends on every redeploy
// ("app-<uuid>-143303502430" → "app-<uuid>"), plus the resource uuid inside.
// A database's public-port proxy ("<uuid>-proxy") keeps its name as key (its
// own row, not the database's) but carries the database's uuid. A Swarm task
// container drops its task id the same way ("sead_mrea.1.<task>" →
// "sead_mrea.1"), uuid "". A preview ("<uuid>-pr-7") keeps its name as key
// and carries its application's uuid. Other names come back unchanged with
// uuid "".
func ContainerKey(name string) (key, uuid string) {
	if m := dbProxy.FindStringSubmatch(name); m != nil {
		return name, m[1]
	}
	if m := swarmTask.FindStringSubmatch(name); m != nil {
		return m[1], ""
	}
	m := containerName.FindStringSubmatch(name)
	if m == nil {
		return name, ""
	}
	if m[1] == "" {
		return m[2] + m[4], m[2]
	}
	return m[1] + "-" + m[2] + m[4], m[2]
}
