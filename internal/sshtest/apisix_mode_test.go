package sshtest

import "testing"

func TestSetAPISIXModes(t *testing.T) {
	gw := []string{"gateway.sead.pi.gov.br", "10.0.122.89"}
	gestor := []string{"http://api-gestor.10.0.122.91.sslip.io:80"}
	routes := []APISIXRoute{
		{ID: "gestor", Plugins: []string{"openid-connect", "proxy-rewrite", "serverless-post-function"}, Targets: gestor, Hosts: gw},
		{ID: "gestor-public", Plugins: []string{"proxy-rewrite"}, Targets: gestor, Hosts: gw},
		{ID: "realm-token", Targets: []string{"http://keycloak:8080"}},
		{ID: "bridge", Plugins: []string{"proxy-rewrite"}, Targets: []string{"http://api-bridge.10.0.122.91.sslip.io:80"}},
		{ID: "airflow", Plugins: []string{"proxy-rewrite"}, Hosts: []string{"api-gateway.10.0.122.89.sslip.io", "10.0.122.89"}},
		{ID: "legado-no-hosts", Plugins: []string{"proxy-rewrite"}, Hosts: []string{}},
		{ID: "off", Plugins: []string{"openid-connect"}, Disabled: true},
	}
	setAPISIXModes(routes)
	want := map[string]struct {
		mode     string
		internal bool
	}{
		"gestor": {APISIXModeToken, false}, "gestor-public": {APISIXModePublic, false},
		"realm-token": {APISIXModeKeycloak, false}, "bridge": {APISIXModePassthrough, false},
		"airflow": {APISIXModePassthrough, true}, "legado-no-hosts": {APISIXModePassthrough, false},
		"off": {APISIXModeToken, false},
	}
	for _, r := range routes {
		if w := want[r.ID]; r.Mode != w.mode || r.Internal != w.internal {
			t.Errorf("%s = %q internal %v, want %q %v", r.ID, r.Mode, r.Internal, w.mode, w.internal)
		}
	}
}
