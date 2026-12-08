package database

import (
	"strings"
	"testing"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/pgtest"
)

// v143: the records the Coolify sync made from an IP fqdn go to the trash;
// an IP someone typed and a real name stay. Runs again on top of itself.
func TestMigracaoV143(t *testing.T) {
	d, err := OpenDSN(pgtest.SchemaDSN(t), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer d.Close()
	var mig string
	for _, m := range migrationsPostgres {
		if strings.Contains(m, "observacoes LIKE 'Coolify:%'") {
			mig = m
		}
	}
	if mig == "" {
		t.Fatal("migration not found")
	}
	for _, r := range [][2]string{
		{"10.0.122.89", "Coolify: Gateway de APIs"},
		{"10.0.0.1", "cadastrado à mão"},
		{"gw.pi.gov.br", "Coolify: Gateway de APIs"},
	} {
		if _, err := d.SQL.Exec(`INSERT INTO dns_records (domain, observacoes) VALUES (?, ?)`, r[0], r[1]); err != nil {
			t.Fatalf("seed %s: %v", r[0], err)
		}
	}
	for range 2 {
		if _, err := d.SQL.Exec(mig); err != nil {
			t.Fatalf("run: %v", err)
		}
	}
	rows, err := d.SQL.Query(`SELECT domain FROM dns_records WHERE deleted_at IS NOT NULL ORDER BY domain`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var trashed []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		trashed = append(trashed, s)
	}
	if strings.Join(trashed, ",") != "10.0.122.89" {
		t.Fatalf("trashed = %v, want [10.0.122.89]", trashed)
	}
}
