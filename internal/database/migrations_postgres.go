package database

// migrationsPostgres is the ordered list of PostgreSQL SQL statements. Each
// index is the version number and must stay aligned 1:1 with migrationsSQLite
// so the same schema_migrations table tracks progress across both backends.
//
// Translation rules applied:
//   - INTEGER PRIMARY KEY AUTOINCREMENT -> BIGSERIAL PRIMARY KEY
//   - BLOB                              -> BYTEA
//   - DATETIME                          -> TIMESTAMPTZ
//   - REAL                              -> DOUBLE PRECISION
//   - INSERT OR IGNORE                  -> INSERT ... ON CONFLICT DO NOTHING
//   - Boolean 0/1 INTEGER columns that Go reads into `bool` fields are
//     expressed as BOOLEAN so the driver coerces them natively. Go code
//     passes Go bools through `?` placeholders unchanged.
//   - PRAGMAs and other SQLite-only directives are dropped.
//   - Version 38's rebuild-via-temp-table trick is replaced with a
//     straight ALTER TABLE since Postgres supports nullable column changes
//     in place. The resulting schema is equivalent.
var migrationsPostgres = []string{
	// Version 0
	`CREATE TABLE IF NOT EXISTS users (
		id            BIGSERIAL PRIMARY KEY,
		username      TEXT NOT NULL UNIQUE,
		password_hash TEXT NOT NULL,
		display_name  TEXT NOT NULL DEFAULT '',
		role          TEXT NOT NULL DEFAULT 'viewer',
		created_at    TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at    TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS sessions (
		token      TEXT PRIMARY KEY,
		user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		expires_at TIMESTAMPTZ NOT NULL,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);
	CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions(expires_at);`,

	// Version 1
	`CREATE TABLE IF NOT EXISTS enum_options (
		category   TEXT NOT NULL,
		value      TEXT NOT NULL,
		sort_order INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (category, value)
	);
	INSERT INTO enum_options (category, value, sort_order) VALUES
		('hospedagem', 'ETIPI', 0),
		('hospedagem', 'ETIPI/AWS', 1),
		('hospedagem', 'AWS', 2),
		('hospedagem', 'Hostinger', 3),
		('hospedagem', 'DigitalOcean', 4),
		('hospedagem', 'Azure', 5),
		('hospedagem', 'GCP', 6),
		('hospedagem', 'On-Premise', 7),
		('situacao', 'active', 0),
		('situacao', 'inactive', 1),
		('situacao', 'maintenance', 2),
		('tipo_maquina', 'VPS', 0),
		('tipo_maquina', 'Dedicated', 1),
		('tipo_maquina', 'Container', 2),
		('tipo_maquina', 'VM', 3),
		('tipo_maquina', 'Bare Metal', 4),
		('orchestrator_type', 'Docker', 0),
		('orchestrator_type', 'Docker Swarm', 1),
		('orchestrator_type', 'Kubernetes', 2),
		('orchestrator_type', 'Portainer', 3)
	ON CONFLICT DO NOTHING;`,

	// Version 2: hosts
	`CREATE TABLE IF NOT EXISTS hosts (
		id                            BIGSERIAL PRIMARY KEY,
		nickname                      TEXT NOT NULL,
		oficial_slug                  TEXT NOT NULL UNIQUE,
		hostname                      TEXT NOT NULL DEFAULT '',
		hospedagem                    TEXT NOT NULL DEFAULT '',
		tipo_maquina                  TEXT NOT NULL DEFAULT '',
		"user"                        TEXT NOT NULL DEFAULT '',
		has_password                  BOOLEAN NOT NULL DEFAULT FALSE,
		password_ciphertext           BYTEA,
		password_nonce                BYTEA,
		has_key                       BOOLEAN NOT NULL DEFAULT FALSE,
		key_path                      TEXT NOT NULL DEFAULT '',
		port                          TEXT NOT NULL DEFAULT '22',
		identities_only               TEXT NOT NULL DEFAULT '',
		proxy_jump                    TEXT NOT NULL DEFAULT '',
		forward_agent                 TEXT NOT NULL DEFAULT '',
		description                   TEXT NOT NULL DEFAULT '',
		setor_responsavel             TEXT NOT NULL DEFAULT '',
		responsavel_interno           TEXT NOT NULL DEFAULT '',
		contato_responsavel_interno   TEXT NOT NULL DEFAULT '',
		acesso_empresa_externa        BOOLEAN NOT NULL DEFAULT FALSE,
		empresa_responsavel           TEXT NOT NULL DEFAULT '',
		responsavel_externo           TEXT NOT NULL DEFAULT '',
		contato_responsavel_externo   TEXT NOT NULL DEFAULT '',
		recurso_cpu                   TEXT NOT NULL DEFAULT '',
		recurso_ram                   TEXT NOT NULL DEFAULT '',
		recurso_armazenamento         TEXT NOT NULL DEFAULT '',
		situacao                      TEXT NOT NULL DEFAULT 'active',
		precisa_manutencao            BOOLEAN NOT NULL DEFAULT FALSE,
		observacoes                   TEXT NOT NULL DEFAULT '',
		created_at                    TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at                    TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_hosts_situacao ON hosts(situacao);
	CREATE INDEX IF NOT EXISTS idx_hosts_hospedagem ON hosts(hospedagem);`,

	// Version 3: orchestrators
	`CREATE TABLE IF NOT EXISTS orchestrators (
		id          BIGSERIAL PRIMARY KEY,
		host_id     BIGINT NOT NULL UNIQUE REFERENCES hosts(id) ON DELETE CASCADE,
		type        TEXT NOT NULL DEFAULT '',
		version     TEXT NOT NULL DEFAULT '',
		observacoes TEXT NOT NULL DEFAULT '',
		created_at  TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at  TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);`,

	// Version 4: DNS
	`CREATE TABLE IF NOT EXISTS dns_records (
		id          BIGSERIAL PRIMARY KEY,
		domain      TEXT NOT NULL UNIQUE,
		has_https   BOOLEAN NOT NULL DEFAULT FALSE,
		situacao    TEXT NOT NULL DEFAULT 'active',
		responsavel TEXT NOT NULL DEFAULT '',
		observacoes TEXT NOT NULL DEFAULT '',
		created_at  TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at  TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS dns_host_links (
		dns_id  BIGINT NOT NULL REFERENCES dns_records(id) ON DELETE CASCADE,
		host_id BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		PRIMARY KEY (dns_id, host_id)
	);`,

	// Version 5: projects
	`CREATE TABLE IF NOT EXISTS projects (
		id                              BIGSERIAL PRIMARY KEY,
		name                            TEXT NOT NULL,
		description                     TEXT NOT NULL DEFAULT '',
		situacao                        TEXT NOT NULL DEFAULT 'active',
		setor_responsavel               TEXT NOT NULL DEFAULT '',
		responsavel                     TEXT NOT NULL DEFAULT '',
		tem_empresa_externa_responsavel BOOLEAN NOT NULL DEFAULT FALSE,
		contato_empresa_responsavel     TEXT NOT NULL DEFAULT '',
		is_directly_managed             BOOLEAN NOT NULL DEFAULT TRUE,
		is_responsible                  BOOLEAN NOT NULL DEFAULT TRUE,
		gitlab_url                      TEXT NOT NULL DEFAULT '',
		documentation_url               TEXT NOT NULL DEFAULT '',
		created_at                      TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at                      TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS project_responsaveis (
		id         BIGSERIAL PRIMARY KEY,
		project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		nome       TEXT NOT NULL,
		contato    TEXT NOT NULL DEFAULT '',
		UNIQUE(project_id, nome)
	);`,

	// Version 6: services
	`CREATE TABLE IF NOT EXISTS services (
		id                   BIGSERIAL PRIMARY KEY,
		nickname             TEXT NOT NULL,
		project_id           BIGINT REFERENCES projects(id) ON DELETE SET NULL,
		description          TEXT NOT NULL DEFAULT '',
		technology_stack     TEXT NOT NULL DEFAULT '',
		orchestrator_managed BOOLEAN NOT NULL DEFAULT FALSE,
		is_directly_managed  BOOLEAN NOT NULL DEFAULT TRUE,
		is_responsible       BOOLEAN NOT NULL DEFAULT TRUE,
		developed_by         TEXT NOT NULL DEFAULT 'internal',
		gitlab_url           TEXT NOT NULL DEFAULT '',
		documentation_url    TEXT NOT NULL DEFAULT '',
		created_at           TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at           TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS service_host_links (
		service_id BIGINT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
		host_id    BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		PRIMARY KEY (service_id, host_id)
	);
	CREATE TABLE IF NOT EXISTS service_dns_links (
		service_id BIGINT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
		dns_id     BIGINT NOT NULL REFERENCES dns_records(id) ON DELETE CASCADE,
		PRIMARY KEY (service_id, dns_id)
	);`,

	// Version 7: service credentials
	`CREATE TABLE IF NOT EXISTS service_credentials (
		id                     BIGSERIAL PRIMARY KEY,
		service_id             BIGINT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
		role_name              TEXT NOT NULL,
		credentials_ciphertext BYTEA,
		credentials_nonce      BYTEA,
		created_at             TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at             TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(service_id, role_name)
	);`,

	// Version 8: tags
	`CREATE TABLE IF NOT EXISTS tags (
		entity_type TEXT NOT NULL,
		entity_id   BIGINT NOT NULL,
		tag         TEXT NOT NULL,
		PRIMARY KEY (entity_type, entity_id, tag)
	);
	CREATE INDEX IF NOT EXISTS idx_tags_entity ON tags(entity_type, entity_id);
	CREATE INDEX IF NOT EXISTS idx_tags_tag ON tags(tag);`,

	// Version 9: app settings
	`CREATE TABLE IF NOT EXISTS app_settings (
		key        TEXT PRIMARY KEY,
		value      TEXT NOT NULL DEFAULT '',
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	INSERT INTO app_settings (key, value) VALUES
		('app_name', 'SSHCM'),
		('app_color', '#06b6d4'),
		('app_logo', '')
	ON CONFLICT DO NOTHING;`,

	// Version 10: external dependency services
	`ALTER TABLE services ADD COLUMN IF NOT EXISTS is_external_dependency BOOLEAN NOT NULL DEFAULT FALSE;
	ALTER TABLE services ADD COLUMN IF NOT EXISTS external_provider TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS external_url TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS external_contact TEXT NOT NULL DEFAULT '';
	CREATE TABLE IF NOT EXISTS service_dependencies (
		service_id    BIGINT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
		depends_on_id BIGINT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
		PRIMARY KEY (service_id, depends_on_id)
	);`,

	// Version 11: issues
	`CREATE TABLE IF NOT EXISTS issues (
		id          BIGSERIAL PRIMARY KEY,
		project_id  BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		service_id  BIGINT REFERENCES services(id) ON DELETE SET NULL,
		title       TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		status      TEXT NOT NULL DEFAULT 'backlog',
		priority    TEXT NOT NULL DEFAULT 'medium',
		assignee    TEXT NOT NULL DEFAULT '',
		created_by  BIGINT NOT NULL REFERENCES users(id),
		position    DOUBLE PRECISION NOT NULL DEFAULT 0,
		created_at  TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at  TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_issues_project ON issues(project_id);
	CREATE INDEX IF NOT EXISTS idx_issues_service ON issues(service_id);
	CREATE INDEX IF NOT EXISTS idx_issues_status ON issues(project_id, status, position);
	INSERT INTO enum_options (category, value, sort_order) VALUES
		('issue_status', 'backlog', 0),
		('issue_status', 'todo', 1),
		('issue_status', 'in_progress', 2),
		('issue_status', 'review', 3),
		('issue_status', 'done', 4),
		('issue_priority', 'low', 0),
		('issue_priority', 'medium', 1),
		('issue_priority', 'high', 2),
		('issue_priority', 'critical', 3)
	ON CONFLICT DO NOTHING;`,

	// Version 12: releases
	`CREATE TABLE IF NOT EXISTS releases (
		id          BIGSERIAL PRIMARY KEY,
		project_id  BIGINT REFERENCES projects(id) ON DELETE SET NULL,
		title       TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		status      TEXT NOT NULL DEFAULT 'pending',
		target_date TEXT NOT NULL DEFAULT '',
		live_date   TEXT NOT NULL DEFAULT '',
		created_at  TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at  TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_releases_project ON releases(project_id);
	CREATE INDEX IF NOT EXISTS idx_releases_status ON releases(status);
	CREATE TABLE IF NOT EXISTS release_issues (
		release_id BIGINT NOT NULL REFERENCES releases(id) ON DELETE CASCADE,
		issue_id   BIGINT NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
		PRIMARY KEY (release_id, issue_id)
	);`,

	// Version 13: external tools
	`CREATE TABLE IF NOT EXISTS external_tools (
		id            BIGSERIAL PRIMARY KEY,
		name          TEXT NOT NULL,
		description   TEXT NOT NULL DEFAULT '',
		url           TEXT NOT NULL DEFAULT '',
		icon          TEXT NOT NULL DEFAULT '',
		embed_enabled BOOLEAN NOT NULL DEFAULT FALSE,
		sort_order    INTEGER NOT NULL DEFAULT 0,
		created_at    TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at    TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);`,

	// Version 14: host SSH key BYTEA columns
	`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS pub_key_ciphertext BYTEA;
	ALTER TABLE hosts ADD COLUMN IF NOT EXISTS pub_key_nonce BYTEA;
	ALTER TABLE hosts ADD COLUMN IF NOT EXISTS priv_key_ciphertext BYTEA;
	ALTER TABLE hosts ADD COLUMN IF NOT EXISTS priv_key_nonce BYTEA;`,

	// Version 15: entidade_responsavel enum
	`INSERT INTO enum_options (category, value, sort_order) VALUES
		('entidade_responsavel', 'TI', 0),
		('entidade_responsavel', 'Infraestrutura', 1),
		('entidade_responsavel', 'Desenvolvimento', 2),
		('entidade_responsavel', 'Segurança', 3)
	ON CONFLICT DO NOTHING;`,

	// Version 16: contacts + ssh_keys
	`CREATE TABLE IF NOT EXISTS contacts (
		id    BIGSERIAL PRIMARY KEY,
		name  TEXT NOT NULL,
		phone TEXT NOT NULL DEFAULT '',
		UNIQUE(name, phone)
	);
	CREATE TABLE IF NOT EXISTS ssh_keys (
		id                    BIGSERIAL PRIMARY KEY,
		name                  TEXT NOT NULL UNIQUE,
		pub_key_ciphertext    BYTEA,
		pub_key_nonce         BYTEA,
		priv_key_ciphertext   BYTEA,
		priv_key_nonce        BYTEA,
		fingerprint           TEXT NOT NULL DEFAULT '',
		created_at            TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);`,

	// Version 17: host_scans
	`CREATE TABLE IF NOT EXISTS host_scans (
		id         BIGSERIAL PRIMARY KEY,
		host_id    BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		data       TEXT NOT NULL DEFAULT '{}',
		scanned_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_host_scans_host ON host_scans(host_id);`,

	// Version 18: rename enum category
	`UPDATE enum_options SET category = 'entidade_responsavel' WHERE category = 'setor_responsavel';
	INSERT INTO enum_options (category, value, sort_order) VALUES
		('entidade_responsavel', 'TI', 0),
		('entidade_responsavel', 'Infraestrutura', 1),
		('entidade_responsavel', 'Desenvolvimento', 2),
		('entidade_responsavel', 'Segurança', 3)
	ON CONFLICT DO NOTHING;`,

	// Version 19: idempotent host_scans
	`CREATE TABLE IF NOT EXISTS host_scans (
		id         BIGSERIAL PRIMARY KEY,
		host_id    BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		data       TEXT NOT NULL DEFAULT '{}',
		scanned_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_host_scans_host ON host_scans(host_id);`,

	// Version 20
	`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS preferred_auth TEXT NOT NULL DEFAULT '';`,

	// Version 21
	`ALTER TABLE enum_options ADD COLUMN IF NOT EXISTS color TEXT NOT NULL DEFAULT '';
	UPDATE enum_options SET color = '#10b981' WHERE category = 'situacao' AND value = 'active';
	UPDATE enum_options SET color = '#6b7280' WHERE category = 'situacao' AND value = 'inactive';
	UPDATE enum_options SET color = '#f59e0b' WHERE category = 'situacao' AND value = 'maintenance';`,

	// Version 22
	`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS connections_failed INTEGER NOT NULL DEFAULT 0;`,

	// Version 23
	`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS password_test_status TEXT DEFAULT NULL;
	ALTER TABLE hosts ADD COLUMN IF NOT EXISTS key_test_status TEXT DEFAULT NULL;`,

	// Version 24
	`INSERT INTO app_settings (key, value) VALUES
		('alert_resource_critical', '80'),
		('alert_resource_warning', '60'),
		('alert_resource_info_low', '5')
	ON CONFLICT DO NOTHING;`,

	// Version 25: enhanced service model
	`ALTER TABLE services ADD COLUMN IF NOT EXISTS service_type TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS service_subtype TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS deploy_approach TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS orchestrator_tool TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS environment TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS port TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS version TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS repository_url TEXT NOT NULL DEFAULT '';
	INSERT INTO enum_options (category, value, sort_order) VALUES
		('service_type', 'database', 0),
		('service_type', 'infrastructure', 1),
		('service_type', 'api', 2),
		('service_type', 'frontend', 3),
		('service_type', 'fullstack', 4),
		('service_type', 'application', 5),
		('service_type', 'worker', 6),
		('service_type', 'monitoring', 7),
		('service_subtype', 'PostgreSQL', 0),
		('service_subtype', 'MySQL', 1),
		('service_subtype', 'MongoDB', 2),
		('service_subtype', 'Redis', 3),
		('service_subtype', 'SQLite', 4),
		('service_subtype', 'Elasticsearch', 5),
		('service_subtype', 'Nginx', 10),
		('service_subtype', 'Traefik', 11),
		('service_subtype', 'MinIO', 12),
		('service_subtype', 'Airflow', 13),
		('service_subtype', 'Trino', 14),
		('service_subtype', 'Apache', 15),
		('service_subtype', 'Keycloak', 16),
		('service_subtype', 'n8n', 17),
		('service_subtype', 'Metabase', 18),
		('service_subtype', 'Grafana', 19),
		('service_subtype', 'Prefect', 20),
		('service_subtype', 'Kong', 21),
		('service_subtype', 'Portainer', 22),
		('service_subtype', 'Coolify', 23),
		('technology_stack', 'Node.js', 0),
		('technology_stack', 'Python', 1),
		('technology_stack', 'Go', 2),
		('technology_stack', 'Java', 3),
		('technology_stack', 'PHP', 4),
		('technology_stack', 'Ruby', 5),
		('technology_stack', 'Rust', 6),
		('technology_stack', '.NET', 7),
		('technology_stack', 'React', 10),
		('technology_stack', 'Next.js', 11),
		('technology_stack', 'Vue', 12),
		('technology_stack', 'Angular', 13),
		('technology_stack', 'WordPress', 14),
		('deploy_approach', 'dockerfile', 0),
		('deploy_approach', 'docker-compose', 1),
		('deploy_approach', 'standalone', 2),
		('deploy_approach', 'helm', 3),
		('deploy_approach', 'binary', 4),
		('deploy_approach', 'script', 5),
		('deploy_approach', 'package-manager', 6),
		('orchestrator_tool', 'none', 0),
		('orchestrator_tool', 'coolify', 1),
		('orchestrator_tool', 'portainer', 2),
		('orchestrator_tool', 'gitlab-pipeline', 3),
		('orchestrator_tool', 'github-actions', 4),
		('orchestrator_tool', 'manual', 5),
		('environment', 'production', 0),
		('environment', 'staging', 1),
		('environment', 'development', 2),
		('environment', 'shared', 3)
	ON CONFLICT DO NOTHING;
	UPDATE services SET repository_url = gitlab_url WHERE gitlab_url != '';`,

	// Version 26: ssh_keys for passwords
	`ALTER TABLE ssh_keys ADD COLUMN IF NOT EXISTS credential_type TEXT NOT NULL DEFAULT 'key';
	ALTER TABLE ssh_keys ADD COLUMN IF NOT EXISTS password_ciphertext BYTEA;
	ALTER TABLE ssh_keys ADD COLUMN IF NOT EXISTS password_nonce BYTEA;
	ALTER TABLE ssh_keys ADD COLUMN IF NOT EXISTS username TEXT NOT NULL DEFAULT '';
	ALTER TABLE ssh_keys ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';`,

	// Version 27: polymorphic issues
	`ALTER TABLE issues ADD COLUMN IF NOT EXISTS entity_type TEXT NOT NULL DEFAULT 'project';
	ALTER TABLE issues ADD COLUMN IF NOT EXISTS entity_id BIGINT NOT NULL DEFAULT 0;
	ALTER TABLE issues ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'manual';
	ALTER TABLE issues ADD COLUMN IF NOT EXISTS source_ref TEXT NOT NULL DEFAULT '';
	UPDATE issues SET entity_type = 'project', entity_id = project_id;
	CREATE TABLE IF NOT EXISTS issue_assignees (
		issue_id BIGINT NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
		user_id  BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		PRIMARY KEY (issue_id, user_id)
	);
	CREATE INDEX IF NOT EXISTS idx_issues_entity ON issues(entity_type, entity_id);
	CREATE INDEX IF NOT EXISTS idx_issue_assignees_user ON issue_assignees(user_id);`,

	// Version 28: auth provider infrastructure
	`CREATE TABLE IF NOT EXISTS user_external_identities (
		id            BIGSERIAL PRIMARY KEY,
		user_id       BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		provider_name TEXT NOT NULL,
		external_id   TEXT NOT NULL,
		external_data TEXT NOT NULL DEFAULT '{}',
		created_at    TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at    TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(provider_name, external_id)
	);
	CREATE INDEX IF NOT EXISTS idx_uei_user ON user_external_identities(user_id);
	CREATE TABLE IF NOT EXISTS oauth_states (
		state      TEXT PRIMARY KEY,
		provider   TEXT NOT NULL,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		expires_at TIMESTAMPTZ NOT NULL
	);
	ALTER TABLE users ADD COLUMN IF NOT EXISTS auth_provider TEXT NOT NULL DEFAULT 'local';
	ALTER TABLE users ADD COLUMN IF NOT EXISTS email TEXT NOT NULL DEFAULT '';
	INSERT INTO app_settings (key, value) VALUES ('auth_auto_provision', 'true') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('auth_default_role', 'viewer') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('auth_role_sync_enabled', 'false') ON CONFLICT DO NOTHING;`,

	// Version 29: permissions
	`CREATE TABLE IF NOT EXISTS permissions (
		code        TEXT PRIMARY KEY,
		description TEXT NOT NULL DEFAULT '',
		category    TEXT NOT NULL DEFAULT ''
	);
	CREATE TABLE IF NOT EXISTS role_permissions (
		role       TEXT NOT NULL,
		permission TEXT NOT NULL REFERENCES permissions(code) ON DELETE CASCADE,
		PRIMARY KEY (role, permission)
	);
	CREATE TABLE IF NOT EXISTS auth_role_mappings (
		id             BIGSERIAL PRIMARY KEY,
		provider_name  TEXT NOT NULL,
		external_group TEXT NOT NULL,
		local_role     TEXT NOT NULL,
		UNIQUE(provider_name, external_group)
	);
	INSERT INTO permissions (code, description, category) VALUES
		('hosts.view', 'View hosts', 'hosts'),
		('hosts.edit', 'Create and edit hosts', 'hosts'),
		('hosts.delete', 'Delete hosts', 'hosts'),
		('hosts.passwords', 'View host passwords', 'hosts'),
		('dns.view', 'View DNS records', 'dns'),
		('dns.edit', 'Create and edit DNS records', 'dns'),
		('dns.delete', 'Delete DNS records', 'dns'),
		('projects.view', 'View projects', 'projects'),
		('projects.edit', 'Create and edit projects', 'projects'),
		('projects.delete', 'Delete projects', 'projects'),
		('services.view', 'View services', 'services'),
		('services.edit', 'Create and edit services', 'services'),
		('services.delete', 'Delete services', 'services'),
		('issues.view', 'View issues', 'issues'),
		('issues.edit', 'Create and edit issues', 'issues'),
		('issues.delete', 'Delete issues', 'issues'),
		('settings.view', 'View settings', 'settings'),
		('settings.edit', 'Edit settings', 'settings'),
		('users.manage', 'Manage users', 'users'),
		('ssh.operate', 'SSH operations', 'ssh'),
		('backup.manage', 'Backup and restore', 'backup'),
		('integrations.manage', 'Manage integrations', 'integrations'),
		('ai.use', 'Use AI features', 'ai')
	ON CONFLICT DO NOTHING;
	INSERT INTO role_permissions (role, permission) VALUES
		('viewer', 'hosts.view'), ('viewer', 'dns.view'), ('viewer', 'projects.view'),
		('viewer', 'services.view'), ('viewer', 'issues.view'), ('viewer', 'settings.view'),
		('editor', 'hosts.view'), ('editor', 'hosts.edit'),
		('editor', 'dns.view'), ('editor', 'dns.edit'),
		('editor', 'projects.view'), ('editor', 'projects.edit'),
		('editor', 'services.view'), ('editor', 'services.edit'),
		('editor', 'issues.view'), ('editor', 'issues.edit'),
		('editor', 'settings.view'),
		('editor', 'ssh.operate'),
		('editor', 'ai.use'),
		('admin', 'hosts.view'), ('admin', 'hosts.edit'), ('admin', 'hosts.delete'), ('admin', 'hosts.passwords'),
		('admin', 'dns.view'), ('admin', 'dns.edit'), ('admin', 'dns.delete'),
		('admin', 'projects.view'), ('admin', 'projects.edit'), ('admin', 'projects.delete'),
		('admin', 'services.view'), ('admin', 'services.edit'), ('admin', 'services.delete'),
		('admin', 'issues.view'), ('admin', 'issues.edit'), ('admin', 'issues.delete'),
		('admin', 'settings.view'), ('admin', 'settings.edit'),
		('admin', 'users.manage'), ('admin', 'ssh.operate'),
		('admin', 'backup.manage'), ('admin', 'integrations.manage'), ('admin', 'ai.use')
	ON CONFLICT DO NOTHING;`,

	// Version 30: LDAP
	`INSERT INTO app_settings (key, value) VALUES
		('auth_ldap_enabled', 'false'),
		('auth_ldap_host', ''),
		('auth_ldap_port', '636'),
		('auth_ldap_use_tls', 'true'),
		('auth_ldap_skip_verify', 'false'),
		('auth_ldap_base_dn', ''),
		('auth_ldap_bind_dn', ''),
		('auth_ldap_bind_password_cipher', ''),
		('auth_ldap_bind_password_nonce', ''),
		('auth_ldap_user_filter', '(mail=%s)'),
		('auth_ldap_username_attr', 'uid'),
		('auth_ldap_display_name_attr', 'cn'),
		('auth_ldap_email_attr', 'mail'),
		('auth_ldap_fallback_to_local', 'true')
	ON CONFLICT DO NOTHING;`,

	// Version 31: Keycloak
	`INSERT INTO app_settings (key, value) VALUES
		('auth_keycloak_enabled', 'false'),
		('auth_keycloak_base_url', ''),
		('auth_keycloak_realm', 'pi'),
		('auth_keycloak_client_id', ''),
		('auth_keycloak_client_secret_cipher', ''),
		('auth_keycloak_client_secret_nonce', '')
	ON CONFLICT DO NOTHING;`,

	// Version 32: GitLab
	`INSERT INTO app_settings (key, value) VALUES
		('auth_gitlab_enabled', 'false'),
		('auth_gitlab_base_url', 'https://gitlab.com'),
		('auth_gitlab_client_id', ''),
		('auth_gitlab_client_secret_cipher', ''),
		('auth_gitlab_client_secret_nonce', ''),
		('gitlab_integration_enabled', 'false')
	ON CONFLICT DO NOTHING;
	CREATE TABLE IF NOT EXISTS user_gitlab_tokens (
		id                   BIGSERIAL PRIMARY KEY,
		user_id              BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		gitlab_base_url      TEXT NOT NULL DEFAULT 'https://gitlab.com',
		access_token_cipher  BYTEA,
		access_token_nonce   BYTEA,
		refresh_token_cipher BYTEA,
		refresh_token_nonce  BYTEA,
		gitlab_user_id       TEXT NOT NULL DEFAULT '',
		gitlab_username      TEXT NOT NULL DEFAULT '',
		expires_at           TIMESTAMPTZ,
		created_at           TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at           TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(user_id, gitlab_base_url)
	);
	CREATE TABLE IF NOT EXISTS project_gitlab_links (
		id                BIGSERIAL PRIMARY KEY,
		project_id        BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		gitlab_project_id BIGINT NOT NULL,
		gitlab_base_url   TEXT NOT NULL DEFAULT 'https://gitlab.com',
		gitlab_path       TEXT NOT NULL DEFAULT '',
		sync_issues       BOOLEAN NOT NULL DEFAULT FALSE,
		last_synced_at    TIMESTAMPTZ,
		created_at        TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(project_id, gitlab_project_id, gitlab_base_url)
	);`,

	// Version 33: LLM
	`INSERT INTO app_settings (key, value) VALUES
		('llm_enabled', 'false'),
		('llm_base_url', ''),
		('llm_api_key_cipher', ''),
		('llm_api_key_nonce', ''),
		('llm_model_text', 'Qwen/Qwen3-30B-A3B'),
		('llm_model_vision', 'Qwen/Qwen3-VL-30B-A3B-Thinking'),
		('llm_max_tokens', '2000')
	ON CONFLICT DO NOTHING;`,

	// Version 34
	`INSERT INTO app_settings (key, value) VALUES ('auth_active_provider', 'local') ON CONFLICT DO NOTHING;`,

	// Version 35
	`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS role TEXT NOT NULL DEFAULT '';
	ALTER TABLE contacts ADD COLUMN IF NOT EXISTS entity TEXT NOT NULL DEFAULT '';
	CREATE TABLE IF NOT EXISTS host_responsaveis (
		id         BIGSERIAL PRIMARY KEY,
		host_id    BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		contact_id BIGINT NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
		is_main    BOOLEAN NOT NULL DEFAULT FALSE,
		is_externo BOOLEAN NOT NULL DEFAULT FALSE,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_host_responsaveis_host ON host_responsaveis(host_id);
	CREATE TABLE IF NOT EXISTS host_chamados (
		id         BIGSERIAL PRIMARY KEY,
		host_id    BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		chamado_id TEXT NOT NULL DEFAULT '',
		user_id    BIGINT NOT NULL DEFAULT 0,
		date       TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_host_chamados_host ON host_chamados(host_id);
	INSERT INTO contacts (name, phone) SELECT responsavel_interno, contato_responsavel_interno FROM hosts WHERE responsavel_interno != '' ON CONFLICT DO NOTHING;
	INSERT INTO host_responsaveis (host_id, contact_id, is_main, is_externo)
		SELECT h.id, c.id, TRUE, FALSE
		FROM hosts h
		JOIN contacts c ON c.name = h.responsavel_interno AND c.phone = h.contato_responsavel_interno
		WHERE h.responsavel_interno != '';
	INSERT INTO contacts (name, phone) SELECT responsavel_externo, contato_responsavel_externo FROM hosts WHERE responsavel_externo != '' ON CONFLICT DO NOTHING;
	INSERT INTO host_responsaveis (host_id, contact_id, is_main, is_externo)
		SELECT h.id, c.id, TRUE, TRUE
		FROM hosts h
		JOIN contacts c ON c.name = h.responsavel_externo AND c.phone = h.contato_responsavel_externo
		WHERE h.responsavel_externo != '';`,

	// Version 36
	`CREATE TABLE IF NOT EXISTS host_alerts (
		id          BIGSERIAL PRIMARY KEY,
		host_id     BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		type        TEXT NOT NULL,
		level       TEXT NOT NULL DEFAULT 'info',
		message     TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		source      TEXT NOT NULL DEFAULT 'manual',
		created_at  TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at  TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_host_alerts_host ON host_alerts(host_id);
	ALTER TABLE issues ADD COLUMN IF NOT EXISTS expected_end_date TEXT NOT NULL DEFAULT '';
	ALTER TABLE issues ADD COLUMN IF NOT EXISTS start_date TEXT NOT NULL DEFAULT '';
	ALTER TABLE issues ADD COLUMN IF NOT EXISTS end_date TEXT NOT NULL DEFAULT '';
	ALTER TABLE issues ADD COLUMN IF NOT EXISTS alert_id BIGINT REFERENCES host_alerts(id) ON DELETE SET NULL;`,

	// Version 37
	`CREATE TABLE IF NOT EXISTS issue_alert_links (
		issue_id BIGINT NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
		alert_id BIGINT NOT NULL REFERENCES host_alerts(id) ON DELETE CASCADE,
		PRIMARY KEY (issue_id, alert_id)
	);
	INSERT INTO issue_alert_links (issue_id, alert_id)
		SELECT id, alert_id FROM issues WHERE alert_id IS NOT NULL
	ON CONFLICT DO NOTHING;`,

	// Version 38: make project_id nullable (Postgres supports it in-place)
	`ALTER TABLE issues ALTER COLUMN project_id DROP NOT NULL;`,

	// Version 39
	`ALTER TABLE host_alerts ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'active';`,

	// Version 40
	`ALTER TABLE host_chamados ADD COLUMN IF NOT EXISTS title TEXT NOT NULL DEFAULT '';
	ALTER TABLE host_chamados ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'in_execution';`,

	// Version 41
	`ALTER TABLE issues ADD COLUMN IF NOT EXISTS archived BOOLEAN NOT NULL DEFAULT FALSE;`,

	// Version 42
	`CREATE TABLE IF NOT EXISTS dns_responsaveis (
		id         BIGSERIAL PRIMARY KEY,
		dns_id     BIGINT NOT NULL REFERENCES dns_records(id) ON DELETE CASCADE,
		contact_id BIGINT NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
		is_main    BOOLEAN NOT NULL DEFAULT FALSE,
		is_externo BOOLEAN NOT NULL DEFAULT FALSE,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_dns_responsaveis_dns ON dns_responsaveis(dns_id);
	CREATE TABLE IF NOT EXISTS service_responsaveis (
		id         BIGSERIAL PRIMARY KEY,
		service_id BIGINT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
		contact_id BIGINT NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
		is_main    BOOLEAN NOT NULL DEFAULT FALSE,
		is_externo BOOLEAN NOT NULL DEFAULT FALSE,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_service_responsaveis_service ON service_responsaveis(service_id);`,

	// Version 43
	`ALTER TABLE project_responsaveis ADD COLUMN IF NOT EXISTS contact_id BIGINT NOT NULL DEFAULT 0 REFERENCES contacts(id) ON DELETE CASCADE;
	ALTER TABLE project_responsaveis ADD COLUMN IF NOT EXISTS is_main BOOLEAN NOT NULL DEFAULT FALSE;
	ALTER TABLE project_responsaveis ADD COLUMN IF NOT EXISTS is_externo BOOLEAN NOT NULL DEFAULT FALSE;`,

	// Version 44
	`CREATE TABLE IF NOT EXISTS project_host_links (
		project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		host_id    BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		PRIMARY KEY (project_id, host_id)
	);
	CREATE INDEX IF NOT EXISTS idx_project_host_links_host ON project_host_links(host_id);`,

	// Version 45
	`CREATE TABLE IF NOT EXISTS host_operation_logs (
		id             BIGSERIAL PRIMARY KEY,
		host_id        BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		user_id        BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		operation_type TEXT NOT NULL,
		auth_method    TEXT,
		status         TEXT NOT NULL,
		output         TEXT NOT NULL DEFAULT '',
		created_at     TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_op_logs_host ON host_operation_logs(host_id);`,

	// Version 46
	`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS docker_group_status TEXT;`,

	// Version 47
	`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS coolify_server_uuid TEXT;`,

	// Version 48: rename hosts."user" to hosts.ssh_user so model SQL can
	// stop quoting the reserved word. Aligns with SQLite v48.
	`ALTER TABLE hosts RENAME COLUMN "user" TO ssh_user;`,

	// Version 49: link external_tools to services and DNS for sync.
	`ALTER TABLE external_tools ADD COLUMN IF NOT EXISTS service_id BIGINT REFERENCES services(id) ON DELETE SET NULL;
	ALTER TABLE external_tools ADD COLUMN IF NOT EXISTS dns_id BIGINT REFERENCES dns_records(id) ON DELETE SET NULL;
	ALTER TABLE external_tools ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'manual';`,

	// Version 50: service evolution — container discovery, service modes (manual/auto/fixed).
	`ALTER TABLE services ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'manual';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS container_status TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS container_id TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS container_name TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS container_image TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS container_ports TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS discovered_at TIMESTAMPTZ;
	ALTER TABLE services ADD COLUMN IF NOT EXISTS last_seen_at TIMESTAMPTZ;

	UPDATE services SET service_type = 'app-fullstack' WHERE service_type = 'fullstack';
	UPDATE services SET service_type = 'app-frontend' WHERE service_type = 'frontend';
	UPDATE services SET service_type = 'app-api' WHERE service_type = 'api';
	UPDATE enum_options SET value = 'app-fullstack' WHERE category = 'service_type' AND value = 'fullstack';
	UPDATE enum_options SET value = 'app-frontend' WHERE category = 'service_type' AND value = 'frontend';
	UPDATE enum_options SET value = 'app-api' WHERE category = 'service_type' AND value = 'api';

	INSERT INTO enum_options (category, value, sort_order) VALUES
		('service_type', 'nginx', 8),
		('service_type', 'agents', 9),
		('service_type', 'others', 10)
	ON CONFLICT DO NOTHING;

	CREATE INDEX IF NOT EXISTS idx_services_container ON services(container_name, source);`,

	// Version 51: host_remote_users — links a remote-user account (e.g. "coolify")
	// created on a host to the sshcm-managed ssh_keys row whose pubkey was
	// installed in that user's authorized_keys. Used by the Coolify integration
	// to auto-pick the right private key when registering the server.
	`CREATE TABLE IF NOT EXISTS host_remote_users (
		id          BIGSERIAL PRIMARY KEY,
		host_id     BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		username    TEXT NOT NULL,
		ssh_key_id  BIGINT REFERENCES ssh_keys(id) ON DELETE SET NULL,
		created_at  TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at  TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(host_id, username)
	);
	CREATE INDEX IF NOT EXISTS idx_host_remote_users_host ON host_remote_users(host_id);`,

	// Version 52: GitLab Code Management.
	`ALTER TABLE project_gitlab_links ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'project';
	ALTER TABLE project_gitlab_links ADD COLUMN IF NOT EXISTS ref_name TEXT NOT NULL DEFAULT '';
	ALTER TABLE project_gitlab_links ADD COLUMN IF NOT EXISTS display_name TEXT NOT NULL DEFAULT '';

	INSERT INTO app_settings (key, value) VALUES ('gitlab_code_service_token_cipher', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('gitlab_code_service_token_nonce', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('gitlab_code_default_ref', '') ON CONFLICT DO NOTHING;`,

	// Version 53: cache per-project AI analyses.
	`CREATE TABLE IF NOT EXISTS project_ai_analyses (
		project_id    BIGINT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
		content       TEXT NOT NULL DEFAULT '',
		locale        TEXT NOT NULL DEFAULT '',
		commits_used  INTEGER NOT NULL DEFAULT 0,
		repos_used    INTEGER NOT NULL DEFAULT 0,
		generated_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
	);`,

	// Version 54: Grafana integration scaffolding.
	`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS grafana_dashboard_uid TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS grafana_dashboard_uid TEXT NOT NULL DEFAULT '';
	ALTER TABLE host_alerts ADD COLUMN IF NOT EXISTS external_id TEXT NOT NULL DEFAULT '';
	ALTER TABLE host_alerts ADD COLUMN IF NOT EXISTS external_source TEXT NOT NULL DEFAULT '';
	CREATE INDEX IF NOT EXISTS idx_host_alerts_external ON host_alerts(external_source, external_id);

	INSERT INTO app_settings (key, value) VALUES ('grafana_enabled', 'false') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('grafana_base_url', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('grafana_api_token_cipher', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('grafana_api_token_nonce', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('grafana_webhook_secret_cipher', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('grafana_webhook_secret_nonce', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('grafana_host_default_dashboard_uid', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('grafana_service_default_dashboard_uid', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('grafana_prom_remote_write_url', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('grafana_prom_remote_write_username', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('grafana_prom_remote_write_password_cipher', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('grafana_prom_remote_write_password_nonce', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('grafana_datasource_uid', '') ON CONFLICT DO NOTHING;`,

	// Version 55: Outline integration.
	`ALTER TABLE projects ADD COLUMN IF NOT EXISTS outline_collection_id TEXT NOT NULL DEFAULT '';

	INSERT INTO app_settings (key, value) VALUES ('outline_enabled', 'false') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('outline_base_url', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('outline_api_token_cipher', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('outline_api_token_nonce', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('outline_common_collection_id', '') ON CONFLICT DO NOTHING;`,

	// Version 56: GLPI integration.
	`CREATE TABLE IF NOT EXISTS glpi_tokens (
		id                BIGSERIAL PRIMARY KEY,
		name              TEXT NOT NULL UNIQUE,
		description       TEXT NOT NULL DEFAULT '',
		user_token_cipher BYTEA,
		user_token_nonce  BYTEA,
		default_entity_id INTEGER NOT NULL DEFAULT 0,
		created_at        TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at        TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);

	ALTER TABLE host_chamados ADD COLUMN IF NOT EXISTS external_source TEXT NOT NULL DEFAULT '';
	ALTER TABLE host_chamados ADD COLUMN IF NOT EXISTS external_url TEXT NOT NULL DEFAULT '';
	ALTER TABLE host_chamados ADD COLUMN IF NOT EXISTS cached_title TEXT NOT NULL DEFAULT '';
	ALTER TABLE host_chamados ADD COLUMN IF NOT EXISTS cached_status TEXT NOT NULL DEFAULT '';
	ALTER TABLE host_chamados ADD COLUMN IF NOT EXISTS cached_at TIMESTAMPTZ;

	ALTER TABLE projects ADD COLUMN IF NOT EXISTS glpi_token_id BIGINT DEFAULT NULL REFERENCES glpi_tokens(id) ON DELETE SET NULL;
	ALTER TABLE projects ADD COLUMN IF NOT EXISTS glpi_entity_id INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE projects ADD COLUMN IF NOT EXISTS glpi_category_id INTEGER NOT NULL DEFAULT 0;

	CREATE TABLE IF NOT EXISTS alert_chamado_links (
		alert_id   BIGINT NOT NULL REFERENCES host_alerts(id) ON DELETE CASCADE,
		chamado_id BIGINT NOT NULL REFERENCES host_chamados(id) ON DELETE CASCADE,
		PRIMARY KEY(alert_id, chamado_id)
	);

	INSERT INTO app_settings (key, value) VALUES ('glpi_enabled', 'false') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('glpi_base_url', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('glpi_app_token_cipher', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('glpi_app_token_nonce', '') ON CONFLICT DO NOTHING;
	INSERT INTO app_settings (key, value) VALUES ('glpi_default_entity_id', '0') ON CONFLICT DO NOTHING;`,

	// Version 57: GLPI dropdown catalogue.
	`CREATE TABLE IF NOT EXISTS glpi_dropdown_catalogues (
		id           BIGSERIAL PRIMARY KEY,
		itemtype     TEXT NOT NULL UNIQUE,
		options      TEXT NOT NULL DEFAULT '[]',
		option_count INTEGER NOT NULL DEFAULT 0,
		updated_at   TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_by   BIGINT
	);`,

	// Version 58: contacts gain notes + is_external. is_external becomes
	// intrinsic to the contact (a person from an outside org is external
	// regardless of which host references them), replacing the per-junction
	// is_externo flag. Junction is_externo columns are kept for back-compat
	// but Sync* functions stop relying on them.
	`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS notes TEXT NOT NULL DEFAULT '';
	ALTER TABLE contacts ADD COLUMN IF NOT EXISTS is_external BOOLEAN NOT NULL DEFAULT FALSE;
	UPDATE contacts SET is_external = TRUE WHERE id IN (
		SELECT contact_id FROM host_responsaveis WHERE is_externo
		UNION SELECT contact_id FROM dns_responsaveis WHERE is_externo
		UNION SELECT contact_id FROM service_responsaveis WHERE is_externo
		UNION SELECT contact_id FROM project_responsaveis WHERE is_externo AND contact_id > 0
	);`,

	// Version 59: drop deprecated junction is_externo columns (now intrinsic
	// to contacts) and the legacy nome/contato pair on project_responsaveis
	// (replaced by contact_id). Dropping nome implicitly drops the
	// UNIQUE(project_id, nome) constraint in Postgres.
	`ALTER TABLE host_responsaveis DROP COLUMN IF EXISTS is_externo;
	ALTER TABLE dns_responsaveis DROP COLUMN IF EXISTS is_externo;
	ALTER TABLE service_responsaveis DROP COLUMN IF EXISTS is_externo;
	DELETE FROM project_responsaveis WHERE contact_id <= 0;
	ALTER TABLE project_responsaveis DROP COLUMN IF EXISTS is_externo;
	ALTER TABLE project_responsaveis DROP COLUMN IF EXISTS nome;
	ALTER TABLE project_responsaveis DROP COLUMN IF EXISTS contato;`,

	// Version 60: hosts ↔ entidades is now a 1-n relation. host_entidades
	// is the junction; the previous single-string hosts.setor_responsavel
	// is backfilled as the host's main entidade. The legacy column is kept
	// (no longer read by app code) so this migration is non-destructive.
	`CREATE TABLE IF NOT EXISTS host_entidades (
		id         BIGSERIAL PRIMARY KEY,
		host_id    BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		entidade   TEXT NOT NULL,
		is_main    BOOLEAN NOT NULL DEFAULT FALSE,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(host_id, entidade)
	);
	CREATE INDEX IF NOT EXISTS idx_host_entidades_host ON host_entidades(host_id);
	INSERT INTO host_entidades (host_id, entidade, is_main)
		SELECT id, setor_responsavel, TRUE FROM hosts WHERE setor_responsavel != ''
	ON CONFLICT DO NOTHING;`,

	// Version 61: unified secrets manager (Phase 1.3). Same schema, postgres
	// syntax.
	//
	// Translation notes:
	//   - INTEGER PRIMARY KEY AUTOINCREMENT  -> BIGSERIAL PRIMARY KEY
	//   - INTEGER FK columns                 -> BIGINT
	//   - BLOB                               -> BYTEA
	//   - DATETIME                           -> TIMESTAMPTZ
	//   - metadata stays TEXT for portability with sqlite; can be migrated to
	//     JSONB later if server-side querying is needed.
	`CREATE TABLE IF NOT EXISTS secrets (
		id                 BIGSERIAL PRIMARY KEY,
		type               TEXT NOT NULL,
		scope              TEXT NOT NULL,
		visibility         TEXT NOT NULL,
		parent_id          BIGINT,
		owner_user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
		name               TEXT NOT NULL,
		group_label        TEXT,
		description        TEXT,
		payload_ciphertext BYTEA NOT NULL,
		payload_nonce      BYTEA NOT NULL,
		key_version        INTEGER NOT NULL DEFAULT 1,
		created_by         BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
		created_at         TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at         TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		deleted_at         TIMESTAMPTZ,
		CHECK (type IN ('cred','sshkey','password','app_login','env_var')),
		CHECK (scope IN ('service','host','tool','avulso')),
		CHECK (visibility IN ('personal','shared')),
		CHECK ((scope = 'avulso' AND parent_id IS NULL) OR (scope <> 'avulso' AND parent_id IS NOT NULL)),
		CHECK (key_version >= 1)
	);

	CREATE UNIQUE INDEX IF NOT EXISTS idx_secrets_shared_unique
		ON secrets (scope, COALESCE(parent_id, 0), name, COALESCE(group_label, ''))
		WHERE visibility = 'shared' AND deleted_at IS NULL;

	CREATE UNIQUE INDEX IF NOT EXISTS idx_secrets_personal_unique
		ON secrets (scope, COALESCE(parent_id, 0), owner_user_id, name, COALESCE(group_label, ''))
		WHERE visibility = 'personal' AND deleted_at IS NULL;

	CREATE INDEX IF NOT EXISTS idx_secrets_owner_live
		ON secrets (owner_user_id) WHERE deleted_at IS NULL;

	CREATE INDEX IF NOT EXISTS idx_secrets_scope_parent_live
		ON secrets (scope, parent_id) WHERE deleted_at IS NULL;

	CREATE INDEX IF NOT EXISTS idx_secrets_trash
		ON secrets (deleted_at) WHERE deleted_at IS NOT NULL;

	CREATE TABLE IF NOT EXISTS secret_share_links (
		id              BIGSERIAL PRIMARY KEY,
		secret_id       BIGINT NOT NULL REFERENCES secrets(id) ON DELETE CASCADE,
		token_hash      BYTEA NOT NULL,
		expires_at      TIMESTAMPTZ NOT NULL,
		passphrase_hash BYTEA,
		max_views       INTEGER,
		view_count      INTEGER NOT NULL DEFAULT 0,
		created_by      BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
		created_at      TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		revoked_at      TIMESTAMPTZ
	);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_secret_share_links_token   ON secret_share_links(token_hash);
	CREATE INDEX        IF NOT EXISTS idx_secret_share_links_secret  ON secret_share_links(secret_id);
	CREATE INDEX        IF NOT EXISTS idx_secret_share_links_expires ON secret_share_links(expires_at);

	CREATE TABLE IF NOT EXISTS secret_audit_log (
		id            BIGSERIAL PRIMARY KEY,
		secret_id     BIGINT NOT NULL,
		action        TEXT NOT NULL,
		actor_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
		actor_ip      TEXT,
		share_link_id BIGINT,
		metadata      TEXT,
		at            TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		CHECK (action IN ('create','reveal','update','delete','restore','share_create','share_redeem','share_revoke'))
	);
	CREATE INDEX IF NOT EXISTS idx_secret_audit_log_secret ON secret_audit_log(secret_id, at);
	CREATE INDEX IF NOT EXISTS idx_secret_audit_log_actor  ON secret_audit_log(actor_user_id, at);`,

	// Version 62: soft-delete for external_tools.
	`ALTER TABLE external_tools ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;
	CREATE INDEX IF NOT EXISTS idx_external_tools_live    ON external_tools (id) WHERE deleted_at IS NULL;
	CREATE INDEX IF NOT EXISTS idx_external_tools_trash   ON external_tools (deleted_at) WHERE deleted_at IS NOT NULL;`,

	// Version 63: payload columns on secret_share_links (D4 design).
	`ALTER TABLE secret_share_links ADD COLUMN IF NOT EXISTS payload_ciphertext BYTEA;
	ALTER TABLE secret_share_links ADD COLUMN IF NOT EXISTS payload_nonce BYTEA;`,

	// Version 64: extend scope enum to include 'projeto'. Postgres lets
	// us swap the CHECK constraint in place — no table-rebuild needed.
	// The constraint name follows the postgres default
	// (<table>_<column>_check) but we DROP IF EXISTS in case a future
	// schema dump produced a non-default name.
	`ALTER TABLE secrets DROP CONSTRAINT IF EXISTS secrets_scope_check;
	ALTER TABLE secrets ADD CONSTRAINT secrets_scope_check
		CHECK (scope IN ('service','host','tool','avulso','projeto'));`,

	// Version 65: Atlas REST API catalog (Phase A).
	`CREATE TABLE IF NOT EXISTS api_catalog (
		id            BIGSERIAL PRIMARY KEY,
		scope         TEXT NOT NULL,
		parent_id     BIGINT,
		name          TEXT NOT NULL,
		description   TEXT NOT NULL DEFAULT '',
		source_type   TEXT NOT NULL,
		source_url    TEXT NOT NULL DEFAULT '',
		external_url  TEXT NOT NULL DEFAULT '',
		spec_version  TEXT NOT NULL DEFAULT '',
		spec_json     TEXT NOT NULL,
		spec_hash     TEXT NOT NULL DEFAULT '',
		title         TEXT NOT NULL DEFAULT '',
		version_label TEXT NOT NULL DEFAULT '',
		owner_user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
		created_by    BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
		created_at    TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at    TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		deleted_at    TIMESTAMPTZ,
		CHECK (scope IN ('projeto','avulso')),
		CHECK (source_type IN ('upload','url')),
		CHECK ((scope = 'avulso' AND parent_id IS NULL) OR (scope = 'projeto' AND parent_id IS NOT NULL))
	);
	CREATE INDEX IF NOT EXISTS idx_api_catalog_scope_parent ON api_catalog (scope, parent_id) WHERE deleted_at IS NULL;
	CREATE INDEX IF NOT EXISTS idx_api_catalog_owner        ON api_catalog (owner_user_id) WHERE deleted_at IS NULL;`,

	// Version 66: derived operation index.
	`CREATE TABLE IF NOT EXISTS api_operations (
		id           BIGSERIAL PRIMARY KEY,
		api_id       BIGINT NOT NULL REFERENCES api_catalog(id) ON DELETE CASCADE,
		method       TEXT NOT NULL,
		path         TEXT NOT NULL,
		operation_id TEXT NOT NULL DEFAULT '',
		summary      TEXT NOT NULL DEFAULT '',
		description  TEXT NOT NULL DEFAULT '',
		tags         TEXT NOT NULL DEFAULT '[]',
		op_key       TEXT NOT NULL,
		sort_order   INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX        IF NOT EXISTS idx_api_operations_api ON api_operations (api_id);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_api_operations_key ON api_operations (api_id, op_key);`,

	// Version 67: generic share bundles (Phase D; live-resolve, no sealed
	// payload).
	`CREATE TABLE IF NOT EXISTS share_bundles (
		id              BIGSERIAL PRIMARY KEY,
		token_hash      BYTEA NOT NULL,
		title           TEXT NOT NULL DEFAULT '',
		expires_at      TIMESTAMPTZ NOT NULL,
		passphrase_hash BYTEA,
		max_views       INTEGER,
		view_count      INTEGER NOT NULL DEFAULT 0,
		created_by      BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
		created_at      TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		revoked_at      TIMESTAMPTZ
	);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_share_bundles_token   ON share_bundles (token_hash);
	CREATE INDEX        IF NOT EXISTS idx_share_bundles_expires ON share_bundles (expires_at);
	CREATE INDEX        IF NOT EXISTS idx_share_bundles_creator ON share_bundles (created_by);`,

	// Version 68: bundle items.
	`CREATE TABLE IF NOT EXISTS share_bundle_items (
		id         BIGSERIAL PRIMARY KEY,
		bundle_id  BIGINT NOT NULL REFERENCES share_bundles(id) ON DELETE CASCADE,
		item_type  TEXT NOT NULL,
		ref_id     BIGINT NOT NULL,
		selector   TEXT,
		sort_order INTEGER NOT NULL DEFAULT 0,
		CHECK (item_type IN ('secret','api_doc'))
	);
	CREATE INDEX IF NOT EXISTS idx_share_bundle_items_bundle ON share_bundle_items (bundle_id);`,

	// Version 69: base_url + docs_url on api_catalog.
	`ALTER TABLE api_catalog ADD COLUMN IF NOT EXISTS base_url TEXT NOT NULL DEFAULT '';
	ALTER TABLE api_catalog ADD COLUMN IF NOT EXISTS docs_url TEXT NOT NULL DEFAULT '';`,

	// Version 70 (R3): unify *_responsaveis into one polymorphic table.
	// is_main is BOOLEAN here (Go reads it into bool).
	`CREATE TABLE IF NOT EXISTS responsaveis (
		id          BIGSERIAL PRIMARY KEY,
		entity_type TEXT NOT NULL CHECK (entity_type IN ('host','dns','service','project')),
		entity_id   BIGINT NOT NULL,
		contact_id  BIGINT NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
		is_main     BOOLEAN NOT NULL DEFAULT FALSE,
		UNIQUE(entity_type, entity_id, contact_id)
	);
	INSERT INTO responsaveis (entity_type, entity_id, contact_id, is_main)
		SELECT 'host', host_id, contact_id, is_main FROM host_responsaveis WHERE contact_id > 0
		ON CONFLICT (entity_type, entity_id, contact_id) DO NOTHING;
	INSERT INTO responsaveis (entity_type, entity_id, contact_id, is_main)
		SELECT 'dns', dns_id, contact_id, is_main FROM dns_responsaveis WHERE contact_id > 0
		ON CONFLICT (entity_type, entity_id, contact_id) DO NOTHING;
	INSERT INTO responsaveis (entity_type, entity_id, contact_id, is_main)
		SELECT 'service', service_id, contact_id, is_main FROM service_responsaveis WHERE contact_id > 0
		ON CONFLICT (entity_type, entity_id, contact_id) DO NOTHING;
	INSERT INTO responsaveis (entity_type, entity_id, contact_id, is_main)
		SELECT 'project', project_id, contact_id, is_main FROM project_responsaveis WHERE contact_id > 0
		ON CONFLICT (entity_type, entity_id, contact_id) DO NOTHING;
	DROP TABLE host_responsaveis;
	DROP TABLE dns_responsaveis;
	DROP TABLE service_responsaveis;
	DROP TABLE project_responsaveis;
	CREATE INDEX IF NOT EXISTS idx_responsaveis_entity ON responsaveis (entity_type, entity_id);`,

	// Version 71 (R3): app_settings cipher sprawl → app_secrets.
	`CREATE TABLE IF NOT EXISTS app_secrets (
		key    TEXT PRIMARY KEY,
		cipher TEXT NOT NULL DEFAULT '',
		nonce  TEXT NOT NULL DEFAULT ''
	);
	INSERT INTO app_secrets (key, cipher, nonce)
		SELECT substr(c.key, 1, length(c.key) - 7), c.value, n.value
		FROM app_settings c
		JOIN app_settings n ON n.key = substr(c.key, 1, length(c.key) - 7) || '_nonce'
		WHERE c.key LIKE '%\_cipher' ESCAPE '\' AND c.value <> ''
		ON CONFLICT (key) DO NOTHING;
	DELETE FROM app_settings WHERE key LIKE '%\_cipher' ESCAPE '\' OR key LIKE '%\_nonce' ESCAPE '\';`,

	// Version 72 (R3): retire secret_share_links.
	`DROP TABLE IF EXISTS secret_share_links;`,

	// Version 73 (R3 optional): extend soft-delete to hosts/services/projects.
	// Symmetric with sqlite: just add the column; the slug stays reserved
	// while soft-deleted (restore, don't recreate).
	`ALTER TABLE hosts    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;
	ALTER TABLE services ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;
	ALTER TABLE projects ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;`,

	// Version 74 (P2): promote host-scan resource metrics from display-string
	// JSON ("45%", "1.2 GB") to typed numeric columns so the host list can sort
	// /filter on them in SQL (impossible against the opaque data blob). New scans
	// populate these at ingest (HostScanRepo.Create); this backfills existing
	// rows by parsing the stored JSON. data is always json.Marshal output, so the
	// ::jsonb cast is safe; non-numeric/empty values become NULL.
	`ALTER TABLE host_scans ADD COLUMN IF NOT EXISTS cpu_pct          DOUBLE PRECISION;
	ALTER TABLE host_scans ADD COLUMN IF NOT EXISTS ram_pct          DOUBLE PRECISION;
	ALTER TABLE host_scans ADD COLUMN IF NOT EXISTS disk_pct         DOUBLE PRECISION;
	ALTER TABLE host_scans ADD COLUMN IF NOT EXISTS containers_count INTEGER;
	UPDATE host_scans SET
		cpu_pct  = NULLIF(regexp_replace(COALESCE(data::jsonb->>'cpu_usage',''),    '[^0-9.]', '', 'g'), '')::double precision,
		ram_pct  = NULLIF(regexp_replace(COALESCE(data::jsonb->>'ram_percent',''),  '[^0-9.]', '', 'g'), '')::double precision,
		disk_pct = NULLIF(regexp_replace(COALESCE(data::jsonb->>'disk_percent',''), '[^0-9.]', '', 'g'), '')::double precision,
		containers_count = CASE WHEN jsonb_typeof(data::jsonb->'containers') = 'array'
			THEN jsonb_array_length(data::jsonb->'containers') ELSE 0 END
	WHERE data IS NOT NULL AND data <> '';`,

	// Version 75: soft-delete for share bundles. Previously the janitor
	// hard-deleted expired bundles (cascading away their items and the token
	// identity), so a link past expiry+grace was unrecoverable. With a
	// deleted_at column the janitor archives instead of destroying, the owner
	// list can surface archived links, and RenewBundle revives them under the
	// SAME token. The partial index keeps the janitor sweep cheap.
	`ALTER TABLE share_bundles ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;
	CREATE INDEX IF NOT EXISTS idx_share_bundles_active ON share_bundles (expires_at) WHERE deleted_at IS NULL;`,

	// Version 76: allow never-expiring share bundles. expires_at becomes
	// nullable — NULL means "no expiry" (redeemable until revoked; the janitor
	// never archives it since NULL never matches expires_at < threshold).
	`ALTER TABLE share_bundles ALTER COLUMN expires_at DROP NOT NULL;`,

	// Version 77: editable description (free-text note) on share bundles. title
	// already exists; this adds the companion long-form field shown on the guest
	// reveal page. NOT NULL DEFAULT '' so every existing row reads back cleanly.
	`ALTER TABLE share_bundles ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';`,

	// Version 78: per-access network-metadata log for share bundles. Redemption
	// is anonymous, so this records only network metadata (timestamp, caller IP,
	// user-agent, whether a passphrase gated the reveal) — never an identity. The
	// FK cascades on a true hard-delete; soft-delete keeps the parent row so the
	// log survives. The (bundle_id, accessed_at DESC) index serves the owner's
	// newest-first read.
	`CREATE TABLE IF NOT EXISTS share_bundle_access_log (
		id              BIGSERIAL PRIMARY KEY,
		bundle_id       BIGINT NOT NULL REFERENCES share_bundles(id) ON DELETE CASCADE,
		accessed_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		remote_ip       TEXT NOT NULL DEFAULT '',
		user_agent      TEXT NOT NULL DEFAULT '',
		used_passphrase BOOLEAN NOT NULL DEFAULT FALSE
	);
	CREATE INDEX IF NOT EXISTS idx_share_bundle_access_log_bundle
		ON share_bundle_access_log (bundle_id, accessed_at DESC);`,

	// Version 79: share Outline wiki content. Two new item_types (wiki_doc,
	// wiki_collection) reference Outline objects, whose IDs are string UUIDs and
	// so cannot use the BIGINT ref_id. ref_key TEXT carries the UUID (ref_id
	// stays 0 for wiki rows); secret/api_doc rows keep using ref_id untouched.
	// The item_type CHECK from v68 is auto-named share_bundle_items_item_type_check
	// (Postgres default for a single-column table CHECK); DROP IF EXISTS keeps this
	// migration safe if the name ever differs. ADD COLUMN ... DEFAULT '' keeps
	// every existing row valid.
	`ALTER TABLE share_bundle_items ADD COLUMN IF NOT EXISTS ref_key TEXT NOT NULL DEFAULT '';
	ALTER TABLE share_bundle_items DROP CONSTRAINT IF EXISTS share_bundle_items_item_type_check;
	ALTER TABLE share_bundle_items ADD CONSTRAINT share_bundle_items_item_type_check
		CHECK (item_type IN ('secret','api_doc','wiki_doc','wiki_collection'));`,

	// Version 80: reusable host credentials. host_remote_users gains a nullable
	// secret_id FK so one shared 'avulso' password credential can be referenced
	// by many (host, username) rows — the password analogue of ssh_key_id.
	// ON DELETE SET NULL unlinks hosts when the library credential is removed
	// rather than cascading. Existing rows default to NULL (per-host resolution).
	`ALTER TABLE host_remote_users
		ADD COLUMN IF NOT EXISTS secret_id BIGINT REFERENCES secrets(id) ON DELETE SET NULL;
	CREATE INDEX IF NOT EXISTS idx_host_remote_users_secret
		ON host_remote_users (secret_id) WHERE secret_id IS NOT NULL;`,

	// Version 81: generalise auto-discovery beyond containers. A scan now
	// reconciles two kinds of workload per host, so identity moves off
	// container_name onto an explicit (discovery_kind, discovery_key) pair:
	//
	//	container | <container name>       — from `docker ps`
	//	host      | <catalog service name> — systemd/process/port evidence
	//
	// container_status keeps its name but is now the shared online/offline
	// lifecycle field for both kinds. Existing container rows backfill from
	// container_name. The 'workers' service_type predates the enum rename in
	// v50 and was never a valid enum_options value — fold it into 'worker'
	// so the service form's select can resolve those rows.
	`ALTER TABLE services ADD COLUMN IF NOT EXISTS discovery_kind TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS discovery_key TEXT NOT NULL DEFAULT '';

	UPDATE services SET discovery_kind = 'container', discovery_key = container_name
		WHERE container_name <> '' AND source IN ('auto', 'fixed') AND discovery_key = '';

	UPDATE services SET service_type = 'worker' WHERE service_type = 'workers';

	CREATE INDEX IF NOT EXISTS idx_services_discovery
		ON services (discovery_kind, discovery_key) WHERE discovery_key <> '';`,

	// Version 82: entidades — hierarchical org units + per-asset visibility.
	//
	//   entidades       strict tree (parent_id), the "who" of visibility
	//   user_entidades  a user belongs to N entidades, at most one primary
	//   asset_entidades polymorphic grant rows: (asset_type, asset_id) is
	//                   created by ONE entidade ('creator'), responsibility of
	//                   N entidades ('responsible'), optionally visible to all
	//                   ('global', entidade_id NULL). No rows ⇒ admin-only.
	//
	// Named asset_type/asset_id (not entity_type/entity_id like responsaveis)
	// because "entity" would collide with "entidade". entidade FKs RESTRICT so
	// deleting an entidade can never silently hide assets or orphan members.
	//
	// Seeds the GovPI tree and backfills every host (and every host-linked
	// service) as created by ETIPI — "all VMs are created by ETIPI". All other
	// existing rows stay unassigned (admin-only) until triaged in Settings.
	`CREATE TABLE IF NOT EXISTS entidades (
		id          BIGSERIAL PRIMARY KEY,
		name        TEXT NOT NULL,
		slug        TEXT NOT NULL UNIQUE,
		parent_id   BIGINT REFERENCES entidades(id) ON DELETE RESTRICT,
		description TEXT NOT NULL DEFAULT '',
		created_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_entidades_parent ON entidades (parent_id);

	CREATE TABLE IF NOT EXISTS user_entidades (
		user_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		entidade_id BIGINT NOT NULL REFERENCES entidades(id) ON DELETE RESTRICT,
		is_primary  BOOLEAN NOT NULL DEFAULT FALSE,
		PRIMARY KEY (user_id, entidade_id)
	);
	CREATE UNIQUE INDEX IF NOT EXISTS uq_user_entidades_primary
		ON user_entidades (user_id) WHERE is_primary;

	CREATE TABLE IF NOT EXISTS asset_entidades (
		id          BIGSERIAL PRIMARY KEY,
		asset_type  TEXT NOT NULL CHECK (asset_type IN
			('host','dns','service','project','contact','tool','ssh_key','api_catalog','secret')),
		asset_id    BIGINT NOT NULL,
		entidade_id BIGINT REFERENCES entidades(id) ON DELETE RESTRICT,
		relation    TEXT NOT NULL CHECK (relation IN ('creator','responsible','global')),
		created_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		CHECK ((relation = 'global') = (entidade_id IS NULL))
	);
	CREATE INDEX IF NOT EXISTS idx_asset_entidades_asset ON asset_entidades (asset_type, asset_id);
	CREATE INDEX IF NOT EXISTS idx_asset_entidades_entidade ON asset_entidades (entidade_id);
	CREATE UNIQUE INDEX IF NOT EXISTS uq_asset_entidades_creator
		ON asset_entidades (asset_type, asset_id) WHERE relation = 'creator';
	CREATE UNIQUE INDEX IF NOT EXISTS uq_asset_entidades_global
		ON asset_entidades (asset_type, asset_id) WHERE relation = 'global';
	CREATE UNIQUE INDEX IF NOT EXISTS uq_asset_entidades_resp
		ON asset_entidades (asset_type, asset_id, entidade_id) WHERE relation = 'responsible';

	INSERT INTO entidades (name, slug) VALUES ('GovPI', 'govpi') ON CONFLICT (slug) DO NOTHING;
	INSERT INTO entidades (name, slug, parent_id)
		SELECT v.name, v.slug, p.id
		FROM (VALUES ('ETIPI','etipi'), ('SEAD-PI','sead-pi'), ('Parceiros','parceiros')) v(name, slug),
		     entidades p WHERE p.slug = 'govpi'
		ON CONFLICT (slug) DO NOTHING;
	INSERT INTO entidades (name, slug, parent_id)
		SELECT v.name, v.slug, p.id
		FROM (VALUES ('NTGD','ntgd'), ('SGA','sga'), ('SGP','sgp'), ('SGI','sgi')) v(name, slug),
		     entidades p WHERE p.slug = 'sead-pi'
		ON CONFLICT (slug) DO NOTHING;
	INSERT INTO entidades (name, slug, parent_id)
		SELECT v.name, v.slug, p.id
		FROM (VALUES ('Trin','trin'), ('Syslae','syslae'), ('Vobys','vobys')) v(name, slug),
		     entidades p WHERE p.slug = 'parceiros'
		ON CONFLICT (slug) DO NOTHING;

	INSERT INTO asset_entidades (asset_type, asset_id, entidade_id, relation)
		SELECT 'host', h.id, e.id, 'creator' FROM hosts h, entidades e WHERE e.slug = 'etipi'
		ON CONFLICT DO NOTHING;
	INSERT INTO asset_entidades (asset_type, asset_id, entidade_id, relation)
		SELECT DISTINCT 'service', l.service_id, e.id, 'creator'
		FROM service_host_links l, entidades e WHERE e.slug = 'etipi'
		ON CONFLICT DO NOTHING;`,

	// Version 83: host_entidades is superseded by asset_entidades (v82 backfilled
	// every host as created by ETIPI; the legacy free-text labels don't map onto
	// the entidade tree and are dropped with the table).
	`DROP TABLE IF EXISTS host_entidades;`,

	// Version 84: TLS certificate of each DNS record's domain, as last read by
	// the on-demand cert scan (latest only, no history). cert_checked_at NULL
	// = never scanned; cert_error set with cert_expires_at NULL = unreachable.
	`ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS cert_not_before TIMESTAMPTZ;
	ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS cert_expires_at TIMESTAMPTZ;
	ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS cert_issuer TEXT NOT NULL DEFAULT '';
	ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS cert_subject TEXT NOT NULL DEFAULT '';
	ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS cert_sans TEXT NOT NULL DEFAULT '';
	ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS cert_error TEXT NOT NULL DEFAULT '';
	ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS cert_checked_at TIMESTAMPTZ;`,

	// Version 85: direct project ↔ DNS links (a project's DNS list is these
	// plus the DNS of its services). Same shape as v44 project_host_links.
	`CREATE TABLE IF NOT EXISTS project_dns_links (
		project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		dns_id     BIGINT NOT NULL REFERENCES dns_records(id) ON DELETE CASCADE,
		PRIMARY KEY (project_id, dns_id)
	);
	CREATE INDEX IF NOT EXISTS idx_project_dns_links_dns ON project_dns_links(dns_id);`,

	// Version 86: Proxmox VE sync. proxmox_id is the cluster resource id
	// ("qemu/101", "lxc/102", "node/pve1"), unique among live hosts;
	// parent_host_id points a guest at the host row of the node it runs on.
	`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS proxmox_id TEXT;
	ALTER TABLE hosts ADD COLUMN IF NOT EXISTS parent_host_id BIGINT REFERENCES hosts(id) ON DELETE SET NULL;
	CREATE UNIQUE INDEX IF NOT EXISTS idx_hosts_proxmox_id ON hosts(proxmox_id) WHERE proxmox_id IS NOT NULL AND deleted_at IS NULL;
	INSERT INTO app_settings (key, value) VALUES
		('proxmox_enabled', 'false'), ('proxmox_base_url', ''), ('proxmox_token_id', ''), ('proxmox_skip_verify', 'false')
		ON CONFLICT DO NOTHING;`,

	// Version 87: service category. service_kind keeps the scan catalog's Kind
	// (database, cache, queue, web, proxy, …) that service_type flattens
	// (cache→database, queue→worker); '' = unclassified. Existing scan rows are
	// classified at startup by ServiceRepo.BackfillKinds. source gets an index
	// for the auto/manual filter.
	`ALTER TABLE services ADD COLUMN IF NOT EXISTS service_kind TEXT NOT NULL DEFAULT '';
	CREATE INDEX IF NOT EXISTS idx_services_service_kind ON services(service_kind);
	CREATE INDEX IF NOT EXISTS idx_services_source ON services(source);`,

	// Version 88: situação roles. Code needs three meanings — active,
	// inactive, maintenance (SSH config, Proxmox power state, "keep a manual
	// maintenance") — while admins rename the situação values freely
	// ("active" became "Ativa"). role pins the meaning to an option whatever
	// its value; producers resolve role → value. Roles go to the factory
	// values and their usual pt-BR renames, first option per role only.
	// Rows that stored the bare role after it stopped being an option value
	// are rewritten to the option that now carries it.
	`ALTER TABLE enum_options ADD COLUMN IF NOT EXISTS role TEXT NOT NULL DEFAULT '';
	UPDATE enum_options o SET role = r.role FROM (
		SELECT DISTINCT ON (role) value, role FROM (
			SELECT value, sort_order, CASE
				WHEN lower(value) IN ('active', 'ativa', 'ativo') THEN 'active'
				WHEN lower(value) IN ('inactive', 'inativa', 'inativo', 'desligada', 'desligado') THEN 'inactive'
				WHEN lower(value) IN ('maintenance', 'em manutenção', 'manutenção') THEN 'maintenance'
			END AS role
			FROM enum_options WHERE category = 'situacao'
		) c WHERE role IS NOT NULL ORDER BY role, sort_order, value
	) r
	WHERE o.category = 'situacao' AND o.value = r.value AND o.role = ''
		AND NOT EXISTS (SELECT 1 FROM enum_options x WHERE x.category = 'situacao' AND x.role = r.role);
	UPDATE hosts h SET situacao = o.value FROM enum_options o
		WHERE o.category = 'situacao' AND o.role <> '' AND h.situacao = o.role AND o.value <> o.role;
	UPDATE dns_records d SET situacao = o.value FROM enum_options o
		WHERE o.category = 'situacao' AND o.role <> '' AND d.situacao = o.role AND o.value <> o.role;
	UPDATE projects p SET situacao = o.value FROM enum_options o
		WHERE o.category = 'situacao' AND o.role <> '' AND p.situacao = o.role AND o.value <> o.role;`,

	// Version 89: embeddable BIs / observability tools of a project, shown
	// in iframes on its Observabilidade tab. Scoped through the project.
	`CREATE TABLE IF NOT EXISTS project_embeds (
		id         BIGSERIAL PRIMARY KEY,
		project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		title      TEXT NOT NULL,
		url        TEXT NOT NULL,
		height     INT NOT NULL DEFAULT 600,
		sort_order INT NOT NULL DEFAULT 0,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_project_embeds_project ON project_embeds(project_id);`,

	// Version 90: releases live inside their project (the standalone page is
	// gone), so a release without one is unreachable: drop them and make the
	// project required. Deleting the project takes its releases along.
	`DELETE FROM releases WHERE project_id IS NULL;
	ALTER TABLE releases DROP CONSTRAINT IF EXISTS releases_project_id_fkey;
	ALTER TABLE releases ADD CONSTRAINT releases_project_id_fkey FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE;
	ALTER TABLE releases ALTER COLUMN project_id SET NOT NULL;`,

	// Version 91: host credentials move into the vault. ssh_keys rows become
	// avulso secrets (legacy_ssh_key_id maps them, filled by the startup
	// vault.MigrateSSHKeysToVault since values must be re-encrypted), hosts
	// link a shared key through host_remote_users.key_secret_id (passwords
	// keep secret_id), and plain metadata columns let lists show the user
	// and group identical values without decrypting. value_fingerprint is a
	// keyed HMAC (vault/derived.go), never a plain hash.
	`ALTER TABLE secrets ADD COLUMN IF NOT EXISTS value_fingerprint BYTEA;
	ALTER TABLE secrets ADD COLUMN IF NOT EXISTS ssh_fingerprint TEXT;
	ALTER TABLE secrets ADD COLUMN IF NOT EXISTS username TEXT;
	ALTER TABLE secrets ADD COLUMN IF NOT EXISTS legacy_ssh_key_id BIGINT;
	CREATE UNIQUE INDEX IF NOT EXISTS uq_secrets_legacy_ssh_key ON secrets (legacy_ssh_key_id, type) WHERE legacy_ssh_key_id IS NOT NULL;
	CREATE INDEX IF NOT EXISTS idx_secrets_value_fp ON secrets (type, value_fingerprint) WHERE deleted_at IS NULL;
	CREATE INDEX IF NOT EXISTS idx_secrets_ssh_fp ON secrets (ssh_fingerprint) WHERE ssh_fingerprint IS NOT NULL AND deleted_at IS NULL;
	ALTER TABLE host_remote_users ADD COLUMN IF NOT EXISTS key_secret_id BIGINT REFERENCES secrets(id) ON DELETE SET NULL;
	CREATE INDEX IF NOT EXISTS idx_hru_key_secret ON host_remote_users (key_secret_id) WHERE key_secret_id IS NOT NULL;`,

	// Version 92: DNS records and contacts go to a trash like hosts, services
	// and projects: delete sets deleted_at, restore clears it, and every live
	// read filters it. The UNIQUE keys stay — a trashed domain or (name,
	// phone) stays reserved until restored, as a trashed host's slug does.
	`ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;
	ALTER TABLE contacts ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;
	CREATE INDEX IF NOT EXISTS idx_dns_records_deleted ON dns_records (deleted_at) WHERE deleted_at IS NOT NULL;
	CREATE INDEX IF NOT EXISTS idx_contacts_deleted ON contacts (deleted_at) WHERE deleted_at IS NOT NULL;`,

	// Version 93: contacts get an e-mail, and the free-text responsável still
	// sitting on DNS records and projects (and hosts edited since v35's copy)
	// becomes a linked contact — only where the asset has no responsável yet,
	// matched by name when a contact exists. Idempotent. The text columns stay
	// (import still reads them) but the UI no longer shows or filters by them.
	`ALTER TABLE contacts ADD COLUMN IF NOT EXISTS email TEXT NOT NULL DEFAULT '';
	INSERT INTO contacts (name, phone)
		SELECT DISTINCT trim(d.responsavel), '' FROM dns_records d
		 WHERE trim(d.responsavel) <> ''
		   AND NOT EXISTS (SELECT 1 FROM contacts c WHERE lower(c.name) = lower(trim(d.responsavel)))
		ON CONFLICT DO NOTHING;
	INSERT INTO contacts (name, phone)
		SELECT DISTINCT trim(p.responsavel), '' FROM projects p
		 WHERE trim(p.responsavel) <> ''
		   AND NOT EXISTS (SELECT 1 FROM contacts c WHERE lower(c.name) = lower(trim(p.responsavel)))
		ON CONFLICT DO NOTHING;
	INSERT INTO contacts (name, phone)
		SELECT DISTINCT trim(h.responsavel_interno), trim(h.contato_responsavel_interno) FROM hosts h
		 WHERE trim(h.responsavel_interno) <> ''
		   AND NOT EXISTS (SELECT 1 FROM contacts c WHERE lower(c.name) = lower(trim(h.responsavel_interno)))
		ON CONFLICT DO NOTHING;
	INSERT INTO responsaveis (entity_type, entity_id, contact_id, is_main)
		SELECT 'dns', d.id, (SELECT c.id FROM contacts c WHERE lower(c.name) = lower(trim(d.responsavel)) ORDER BY c.deleted_at NULLS FIRST, c.id LIMIT 1), TRUE
		  FROM dns_records d
		 WHERE trim(d.responsavel) <> ''
		   AND NOT EXISTS (SELECT 1 FROM responsaveis r WHERE r.entity_type = 'dns' AND r.entity_id = d.id)
		ON CONFLICT DO NOTHING;
	INSERT INTO responsaveis (entity_type, entity_id, contact_id, is_main)
		SELECT 'project', p.id, (SELECT c.id FROM contacts c WHERE lower(c.name) = lower(trim(p.responsavel)) ORDER BY c.deleted_at NULLS FIRST, c.id LIMIT 1), TRUE
		  FROM projects p
		 WHERE trim(p.responsavel) <> ''
		   AND NOT EXISTS (SELECT 1 FROM responsaveis r WHERE r.entity_type = 'project' AND r.entity_id = p.id)
		ON CONFLICT DO NOTHING;
	INSERT INTO responsaveis (entity_type, entity_id, contact_id, is_main)
		SELECT 'host', h.id, (SELECT c.id FROM contacts c WHERE lower(c.name) = lower(trim(h.responsavel_interno)) ORDER BY c.deleted_at NULLS FIRST, c.id LIMIT 1), TRUE
		  FROM hosts h
		 WHERE trim(h.responsavel_interno) <> ''
		   AND NOT EXISTS (SELECT 1 FROM responsaveis r WHERE r.entity_type = 'host' AND r.entity_id = h.id)
		ON CONFLICT DO NOTHING;`,

	// Version 94: personal API tokens. A token acts as its owner (role,
	// permissions, entidades); only its SHA-256 hash is stored, plus a short
	// prefix so the UI can tell tokens apart. Revoke sets revoked_at.
	`CREATE TABLE IF NOT EXISTS api_tokens (
		id           BIGSERIAL PRIMARY KEY,
		user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		name         TEXT NOT NULL,
		token_hash   BYTEA NOT NULL UNIQUE,
		prefix       TEXT NOT NULL,
		expires_at   TIMESTAMPTZ,
		last_used_at TIMESTAMPTZ,
		revoked_at   TIMESTAMPTZ,
		created_at   TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_api_tokens_user ON api_tokens (user_id);`,

	// Version 95: APIs (api_catalog) link to services and projects through
	// link tables instead of the one-project scope/parent_id pair, which is
	// kept (always 'avulso'/NULL from now on) for one release. Existing
	// projeto APIs move into api_project_links. APIs can also have
	// responsáveis now.
	`CREATE TABLE IF NOT EXISTS api_service_links (
		api_id     BIGINT NOT NULL REFERENCES api_catalog(id) ON DELETE CASCADE,
		service_id BIGINT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
		PRIMARY KEY (api_id, service_id)
	);
	CREATE INDEX IF NOT EXISTS idx_api_service_links_service ON api_service_links (service_id);
	CREATE TABLE IF NOT EXISTS api_project_links (
		api_id     BIGINT NOT NULL REFERENCES api_catalog(id) ON DELETE CASCADE,
		project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		PRIMARY KEY (api_id, project_id)
	);
	CREATE INDEX IF NOT EXISTS idx_api_project_links_project ON api_project_links (project_id);
	INSERT INTO api_project_links (api_id, project_id)
		SELECT a.id, a.parent_id FROM api_catalog a JOIN projects p ON p.id = a.parent_id
		 WHERE a.scope = 'projeto'
		ON CONFLICT DO NOTHING;
	ALTER TABLE api_catalog DROP CONSTRAINT IF EXISTS api_catalog_scope_check;
	ALTER TABLE api_catalog DROP CONSTRAINT IF EXISTS api_catalog_check;
	ALTER TABLE api_catalog ALTER COLUMN scope SET DEFAULT 'avulso';
	UPDATE api_catalog SET scope = 'avulso', parent_id = NULL WHERE scope <> 'avulso' OR parent_id IS NOT NULL;
	ALTER TABLE responsaveis DROP CONSTRAINT IF EXISTS responsaveis_entity_type_check;
	ALTER TABLE responsaveis ADD CONSTRAINT responsaveis_entity_type_check
		CHECK (entity_type IN ('host','dns','service','project','api_catalog'));`,

	// Version 96: access keys for catalogued APIs. key_management picks how
	// an API's keys are handled: none, manual (registered by hand) or sead
	// (issued through the SEAD built-in /admin/keys API, whose master key and
	// optional X-API-Key are stored encrypted here and never revealed).
	// api_keys holds one row per key holder; the plaintext of every key
	// Bridge knows lives in the vault as an api_key secret scoped to the API.
	// apis.keys.manage gates issuing, revoking, rotating and revealing keys.
	`ALTER TABLE api_catalog ADD COLUMN IF NOT EXISTS key_management TEXT NOT NULL DEFAULT 'none';
	ALTER TABLE api_catalog DROP CONSTRAINT IF EXISTS api_catalog_key_management_check;
	ALTER TABLE api_catalog ADD CONSTRAINT api_catalog_key_management_check CHECK (key_management IN ('none','manual','sead'));
	ALTER TABLE api_catalog ADD COLUMN IF NOT EXISTS admin_base_url TEXT NOT NULL DEFAULT '';
	ALTER TABLE api_catalog ADD COLUMN IF NOT EXISTS admin_key_cipher BYTEA;
	ALTER TABLE api_catalog ADD COLUMN IF NOT EXISTS admin_key_nonce BYTEA;
	ALTER TABLE api_catalog ADD COLUMN IF NOT EXISTS admin_api_key_cipher BYTEA;
	ALTER TABLE api_catalog ADD COLUMN IF NOT EXISTS admin_api_key_nonce BYTEA;
	ALTER TABLE secrets DROP CONSTRAINT IF EXISTS secrets_scope_check;
	ALTER TABLE secrets ADD CONSTRAINT secrets_scope_check
		CHECK (scope IN ('service','host','tool','avulso','projeto','api_catalog'));
	ALTER TABLE secrets DROP CONSTRAINT IF EXISTS secrets_type_check;
	ALTER TABLE secrets ADD CONSTRAINT secrets_type_check
		CHECK (type IN ('cred','sshkey','password','app_login','env_var','api_key'));
	CREATE TABLE IF NOT EXISTS api_keys (
		id                    BIGSERIAL PRIMARY KEY,
		api_id                BIGINT NOT NULL REFERENCES api_catalog(id) ON DELETE CASCADE,
		label                 TEXT NOT NULL,
		source                TEXT NOT NULL CHECK (source IN ('manual','sead')),
		external_label        TEXT,
		secret_id             BIGINT REFERENCES secrets(id) ON DELETE SET NULL,
		owner                 TEXT NOT NULL DEFAULT '',
		owner_contact_id      BIGINT REFERENCES contacts(id) ON DELETE SET NULL,
		notes                 TEXT NOT NULL DEFAULT '',
		scopes                TEXT NOT NULL DEFAULT '[]',
		rate_limit_per_minute INTEGER,
		expires_at            TIMESTAMPTZ,
		revoked_at            TIMESTAMPTZ,
		grace_until           TIMESTAMPTZ,
		last_used_at          TIMESTAMPTZ,
		lifetime_uses         BIGINT NOT NULL DEFAULT 0,
		synced_at             TIMESTAMPTZ,
		created_by            BIGINT REFERENCES users(id) ON DELETE SET NULL,
		created_at            TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at            TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_api_keys_api ON api_keys (api_id);
	CREATE UNIQUE INDEX IF NOT EXISTS uq_api_keys_external ON api_keys (api_id, external_label) WHERE external_label IS NOT NULL;
	CREATE UNIQUE INDEX IF NOT EXISTS uq_api_keys_label ON api_keys (api_id, label) WHERE revoked_at IS NULL;
	INSERT INTO permissions (code, description, category) VALUES
		('apis.keys.manage', 'Issue, rotate, revoke and reveal API access keys', 'apis')
	ON CONFLICT DO NOTHING;`,

	// Version 97: token scopes. A token now carries scopes (internal/auth
	// scopes.go) that narrow what it can call, a per-minute rate limit and
	// daily usage counts. Tokens issued before scopes existed are expired
	// (they would otherwise keep their owner's full power). users.kind adds
	// service accounts: users that own tokens but can never sign in.
	`ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS scopes TEXT NOT NULL DEFAULT '[]';
	ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS rate_limit_per_minute INTEGER;
	UPDATE api_tokens SET revoked_at = CURRENT_TIMESTAMP WHERE revoked_at IS NULL AND scopes = '[]';
	CREATE TABLE IF NOT EXISTS api_token_usage (
		token_id BIGINT NOT NULL REFERENCES api_tokens(id) ON DELETE CASCADE,
		day      DATE NOT NULL,
		requests BIGINT NOT NULL DEFAULT 0,
		PRIMARY KEY (token_id, day)
	);
	ALTER TABLE users ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'person';
	ALTER TABLE users DROP CONSTRAINT IF EXISTS users_kind_check;
	ALTER TABLE users ADD CONSTRAINT users_kind_check CHECK (kind IN ('person','service'));`,

	// Version 98: Keycloak replaces the SEAD Redis key system. key_management
	// "sead" becomes "keycloak" (one Keycloak client per key, through the
	// keycloak_apis integration); scope_prefix names an API's scopes and
	// clients, backfilled for the two SEAD APIs from their name / base URL.
	// The Redis keys stop working at the cutover: their rows become revoked
	// manual keys, kept for history. The SEAD master/X-API-Key credentials
	// are wiped (columns dropped in v99); admin_base_url stays
	// as the API root for /escopos and /admin/uso.
	`ALTER TABLE api_catalog ADD COLUMN IF NOT EXISTS scope_prefix TEXT NOT NULL DEFAULT '';
	UPDATE api_catalog SET scope_prefix = CASE
			WHEN LOWER(name || ' ' || admin_base_url) LIKE '%servidor%' THEN 'servidores'
			WHEN LOWER(name || ' ' || admin_base_url) LIKE '%sei%' THEN 'sei'
			ELSE scope_prefix END
		WHERE scope_prefix = '' AND key_management = 'sead';
	ALTER TABLE api_catalog DROP CONSTRAINT IF EXISTS api_catalog_key_management_check;
	UPDATE api_catalog SET key_management = 'keycloak' WHERE key_management = 'sead';
	ALTER TABLE api_catalog ADD CONSTRAINT api_catalog_key_management_check CHECK (key_management IN ('none','manual','keycloak'));
	UPDATE api_catalog SET admin_key_cipher = NULL, admin_key_nonce = NULL, admin_api_key_cipher = NULL, admin_api_key_nonce = NULL
		WHERE admin_key_cipher IS NOT NULL OR admin_key_nonce IS NOT NULL OR admin_api_key_cipher IS NOT NULL OR admin_api_key_nonce IS NOT NULL;
	ALTER TABLE api_keys DROP CONSTRAINT IF EXISTS api_keys_source_check;
	UPDATE api_keys SET source = 'manual', external_label = NULL,
			revoked_at = COALESCE(revoked_at, CURRENT_TIMESTAMP),
			notes = CASE WHEN notes = '' THEN 'chave Redis legada' ELSE 'chave Redis legada. ' || notes END,
			updated_at = CURRENT_TIMESTAMP
		WHERE source = 'sead';
	ALTER TABLE api_keys ADD CONSTRAINT api_keys_source_check CHECK (source IN ('manual','keycloak'));`,

	// Version 99: a scope prefix names one API's scopes and Keycloak clients,
	// so it is unique (trashed rows included: Bridge's own entry is found by
	// prefix even in the trash). v98's backfill could give two rows the same
	// prefix: the lowest id keeps it, the others go back to "" for an admin to
	// set. The SEAD credential columns, wiped by v98, are dropped.
	`UPDATE api_catalog a SET scope_prefix = ''
		WHERE a.scope_prefix <> '' AND EXISTS (SELECT 1 FROM api_catalog b WHERE b.scope_prefix = a.scope_prefix AND b.id < a.id);
	CREATE UNIQUE INDEX IF NOT EXISTS api_catalog_scope_prefix_uq ON api_catalog (scope_prefix) WHERE scope_prefix <> '';
	ALTER TABLE api_catalog DROP COLUMN IF EXISTS admin_key_cipher, DROP COLUMN IF EXISTS admin_key_nonce,
		DROP COLUMN IF EXISTS admin_api_key_cipher, DROP COLUMN IF EXISTS admin_api_key_nonce;`,

	// Version 100: an API can be reached at more than one address (through the
	// API gateway and at its origin). base_url stays the primary one; these are
	// the others, labelled and ordered. They live and die with the API row and
	// follow its visibility (no grants of their own).
	`CREATE TABLE IF NOT EXISTS api_catalog_urls (
		id BIGSERIAL PRIMARY KEY,
		api_id BIGINT NOT NULL REFERENCES api_catalog(id) ON DELETE CASCADE,
		label TEXT NOT NULL DEFAULT '',
		url TEXT NOT NULL,
		position INT NOT NULL DEFAULT 0,
		UNIQUE (api_id, url)
	);
	CREATE INDEX IF NOT EXISTS api_catalog_urls_api_idx ON api_catalog_urls (api_id, position);`,

	// Version 101: what Coolify says about a service it runs — the resource
	// (application, compose service or database) behind the container, its
	// Coolify project/environment, the stack it belongs to and the repository
	// it builds from (credentials stripped). Written only by the Coolify sync.
	// project_coolify_links maps a Bridge project to Coolify projects/
	// environments ('' = every environment), so the sync can give unassigned
	// services their project; a project chosen by hand always wins.
	`ALTER TABLE services ADD COLUMN IF NOT EXISTS coolify_resource_uuid TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS coolify_resource_type TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS coolify_project TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS coolify_environment TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS coolify_stack TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS git_repository TEXT NOT NULL DEFAULT '';
	ALTER TABLE services ADD COLUMN IF NOT EXISTS git_branch TEXT NOT NULL DEFAULT '';
	CREATE INDEX IF NOT EXISTS idx_services_coolify_resource ON services (coolify_resource_uuid) WHERE coolify_resource_uuid <> '';
	CREATE TABLE IF NOT EXISTS project_coolify_links (
		project_id          BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		coolify_project     TEXT NOT NULL,
		coolify_environment TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (project_id, coolify_project, coolify_environment)
	);`,

	// Version 102: an API's use cases (Markdown), apart from its description —
	// who calls it and for what. Shown with the description in "Visão geral".
	`ALTER TABLE api_catalog ADD COLUMN IF NOT EXISTS use_cases TEXT NOT NULL DEFAULT '';`,

	// Version 103: where an API comes from — 'propria' (we build and host it),
	// 'terceiro' (third-party software we host: Outline, Airflow…) or
	// 'externa' (someone else hosts it: native SEI, GLPI) — and who provides
	// it. source_type 'manual' registers an API without an OpenAPI spec (SEI
	// is SOAP; vendors may publish none). api_consumer_links records the
	// services that CALL an API, apart from api_service_links (those that
	// serve it).
	`ALTER TABLE api_catalog ADD COLUMN IF NOT EXISTS origem TEXT NOT NULL DEFAULT 'propria';
	ALTER TABLE api_catalog ADD COLUMN IF NOT EXISTS fornecedor TEXT NOT NULL DEFAULT '';
	ALTER TABLE api_catalog DROP CONSTRAINT IF EXISTS api_catalog_origem_check;
	ALTER TABLE api_catalog ADD CONSTRAINT api_catalog_origem_check CHECK (origem IN ('propria','terceiro','externa'));
	ALTER TABLE api_catalog DROP CONSTRAINT IF EXISTS api_catalog_source_type_check;
	ALTER TABLE api_catalog ADD CONSTRAINT api_catalog_source_type_check CHECK (source_type IN ('upload','url','manual'));
	CREATE TABLE IF NOT EXISTS api_consumer_links (
		api_id     BIGINT NOT NULL REFERENCES api_catalog(id) ON DELETE CASCADE,
		service_id BIGINT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
		PRIMARY KEY (api_id, service_id)
	);
	CREATE INDEX IF NOT EXISTS idx_api_consumer_links_service ON api_consumer_links (service_id);`,

	// Version 104: what the domain looks like from outside, as last probed —
	// its DNS answer (A or CNAME and the address/target, usually a proxy's
	// public IP rather than the host's) and the HTTP status on ports 80 and
	// 443 (0 = no response). obs_status sums both up: online, no_content,
	// error, offline. The TLS side stays in the cert_* columns.
	`ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS obs_record_type TEXT NOT NULL DEFAULT '';
	ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS obs_target TEXT NOT NULL DEFAULT '';
	ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS obs_http_status INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS obs_https_status INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS obs_status TEXT NOT NULL DEFAULT '';
	ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS observed_at TIMESTAMPTZ;`,

	// Version 105: share bundles keep their link token and passphrase encrypted
	// with the vault's master key, so an admin can reveal them again (audited).
	// Rows from before keep NULL ciphers = not recoverable. A bundle may name
	// who it is for (a contact, or free text). The access log tells guest
	// redemptions ('redeem') from admin reveals ('reveal', with the actor).
	`ALTER TABLE share_bundles ADD COLUMN IF NOT EXISTS token_cipher BYTEA;
	ALTER TABLE share_bundles ADD COLUMN IF NOT EXISTS token_nonce BYTEA;
	ALTER TABLE share_bundles ADD COLUMN IF NOT EXISTS passphrase_cipher BYTEA;
	ALTER TABLE share_bundles ADD COLUMN IF NOT EXISTS passphrase_nonce BYTEA;
	ALTER TABLE share_bundles ADD COLUMN IF NOT EXISTS recipient_contact_id BIGINT REFERENCES contacts(id) ON DELETE SET NULL;
	ALTER TABLE share_bundles ADD COLUMN IF NOT EXISTS recipient_label TEXT NOT NULL DEFAULT '';
	ALTER TABLE share_bundle_access_log ADD COLUMN IF NOT EXISTS action TEXT NOT NULL DEFAULT 'redeem';
	ALTER TABLE share_bundle_access_log DROP CONSTRAINT IF EXISTS share_bundle_access_log_action_check;
	ALTER TABLE share_bundle_access_log ADD CONSTRAINT share_bundle_access_log_action_check CHECK (action IN ('redeem','reveal'));
	ALTER TABLE share_bundle_access_log ADD COLUMN IF NOT EXISTS actor_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL;`,

	// Version 106: more than one Proxmox VE server (independent clusters, so
	// "qemu/101" can exist on each). The single app_settings config becomes
	// row #1 (its app_secrets hex cipher decoded into BYTEA, same AEAD), and
	// its keys go away; proxmox_enabled stays as the master switch. A host's
	// proxmox_id is unique per server; deleting a server orphans its hosts
	// (SET NULL) instead of deleting them.
	`CREATE TABLE IF NOT EXISTS proxmox_servers (
		id           BIGSERIAL PRIMARY KEY,
		name         TEXT NOT NULL UNIQUE,
		base_url     TEXT NOT NULL DEFAULT '',
		token_id     TEXT NOT NULL DEFAULT '',
		token_cipher BYTEA,
		token_nonce  BYTEA,
		skip_verify  BOOLEAN NOT NULL DEFAULT FALSE,
		enabled      BOOLEAN NOT NULL DEFAULT TRUE,
		created_at   TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		updated_at   TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);
	INSERT INTO proxmox_servers (name, base_url, token_id, token_cipher, token_nonce, skip_verify)
		SELECT 'Proxmox', rtrim(trim(u.value), '/'), COALESCE(trim(t.value), ''),
			decode(NULLIF(s.cipher, ''), 'hex'), decode(NULLIF(s.nonce, ''), 'hex'),
			COALESCE(v.value, 'false') = 'true'
		FROM app_settings u
		LEFT JOIN app_settings t ON t.key = 'proxmox_token_id'
		LEFT JOIN app_settings v ON v.key = 'proxmox_skip_verify'
		LEFT JOIN app_secrets s ON s.key = 'proxmox_token_secret'
		WHERE u.key = 'proxmox_base_url' AND trim(u.value) <> ''
			AND NOT EXISTS (SELECT 1 FROM proxmox_servers);
	ALTER TABLE hosts ADD COLUMN IF NOT EXISTS proxmox_server_id BIGINT REFERENCES proxmox_servers(id) ON DELETE SET NULL;
	UPDATE hosts SET proxmox_server_id = (SELECT MIN(id) FROM proxmox_servers)
		WHERE proxmox_id IS NOT NULL AND proxmox_server_id IS NULL;
	DROP INDEX IF EXISTS idx_hosts_proxmox_id;
	CREATE UNIQUE INDEX IF NOT EXISTS idx_hosts_proxmox_server_pid ON hosts(proxmox_server_id, proxmox_id)
		WHERE proxmox_id IS NOT NULL AND deleted_at IS NULL;
	DELETE FROM app_settings WHERE key IN ('proxmox_base_url', 'proxmox_token_id', 'proxmox_skip_verify');
	DELETE FROM app_secrets WHERE key = 'proxmox_token_secret';`,

	// Version 107: a share bundle can be emailed (link + passphrase) over SMTP.
	// Each send is an access-log row (action 'send', with the actor) naming the
	// address it went to, since mailing the link is as good as revealing it.
	`ALTER TABLE share_bundle_access_log ADD COLUMN IF NOT EXISTS sent_to TEXT NOT NULL DEFAULT '';
	ALTER TABLE share_bundle_access_log DROP CONSTRAINT IF EXISTS share_bundle_access_log_action_check;
	ALTER TABLE share_bundle_access_log ADD CONSTRAINT share_bundle_access_log_action_check CHECK (action IN ('redeem','reveal','send'));`,

	// Version 108: canvases — free-form idea boards, each owned by one entidade
	// (visible like the entidade itself: no asset_entidades grants). content is
	// the board's xyflow JSON, opaque to the server; version guards autosave
	// against concurrent edits.
	`CREATE TABLE IF NOT EXISTS canvases (
		id          BIGSERIAL PRIMARY KEY,
		entidade_id BIGINT NOT NULL REFERENCES entidades(id) ON DELETE CASCADE,
		title       TEXT NOT NULL,
		content     TEXT NOT NULL DEFAULT '{"nodes":[],"edges":[]}',
		version     INT NOT NULL DEFAULT 1,
		created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
		created_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_canvases_entidade ON canvases(entidade_id);`,

	// Version 109: per-user home page preferences (personas, widget order,
	// onboarding state). Opaque JSON owned by the frontend; {} = never set up.
	`ALTER TABLE users ADD COLUMN IF NOT EXISTS home_prefs JSONB NOT NULL DEFAULT '{}'::jsonb;`,

	// Version 110: Coolify Sentinel snapshots — the latest summary per host and
	// per service, written by the manual Sentinel sync and kept apart from the
	// SSH scan (host_scans). Sentinel keeps the history; these are what lists
	// sort on and alerts read. NULL = Sentinel had no value (metrics or traffic
	// off, no matching app key), never 0.
	`CREATE TABLE IF NOT EXISTS sentinel_host_snapshots (
		host_id         BIGINT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
		state           TEXT NOT NULL,
		detail          TEXT NOT NULL DEFAULT '',
		metrics_enabled BOOLEAN NOT NULL DEFAULT FALSE,
		traffic_enabled BOOLEAN NOT NULL DEFAULT FALSE,
		push_ok         BOOLEAN,
		last_push_at    TIMESTAMPTZ,
		cpu_avg_24h     DOUBLE PRECISION,
		cpu_p95_24h     DOUBLE PRECISION,
		mem_p95_24h     DOUBLE PRECISION,
		disk_pct        DOUBLE PRECISION,
		load1           DOUBLE PRECISION,
		synced_at       TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS sentinel_service_snapshots (
		service_id         BIGINT PRIMARY KEY REFERENCES services(id) ON DELETE CASCADE,
		host_id            BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		req_24h            BIGINT,
		s4xx_24h           BIGINT,
		s5xx_24h           BIGINT,
		p50_ms             DOUBLE PRECISION,
		p95_ms             DOUBLE PRECISION,
		p99_ms             DOUBLE PRECISION,
		visitors_24h       BIGINT,
		container_state    TEXT NOT NULL DEFAULT '',
		container_health   TEXT NOT NULL DEFAULT '',
		restart_count      INT,
		prev_restart_count INT,
		cpu_pct            DOUBLE PRECISION,
		mem_pct            DOUBLE PRECISION,
		traefik_bypass     BOOLEAN NOT NULL DEFAULT FALSE,
		synced_at          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_sentinel_service_snapshots_host ON sentinel_service_snapshots(host_id);`,

	// Version 111: vulnerability findings from ETIPI report files and Wazuh.
	// Identity across imports is (source, fingerprint); an import auto-resolves
	// the open findings it no longer lists. No grants of their own: a finding
	// is visible through the host / dns / service / project it links to, and
	// an unlinked one is admin-only. issue_id / glpi_ticket_* record the issue
	// or GLPI ticket opened from a finding.
	`CREATE TABLE IF NOT EXISTS vuln_findings (
		id              BIGSERIAL PRIMARY KEY,
		source          TEXT NOT NULL CHECK (source IN ('etipi','wazuh')),
		fingerprint     TEXT NOT NULL,
		title           TEXT NOT NULL,
		severity        TEXT NOT NULL CHECK (severity IN ('critical','high','medium','low','info')),
		cve             TEXT NOT NULL DEFAULT '',
		cvss            DOUBLE PRECISION,
		cwe             TEXT NOT NULL DEFAULT '',
		scanner         TEXT NOT NULL DEFAULT '',
		target          TEXT NOT NULL DEFAULT '',
		vm_hint         TEXT NOT NULL DEFAULT '',
		evidence        TEXT NOT NULL DEFAULT '',
		risk            TEXT NOT NULL DEFAULT '',
		remediation     TEXT NOT NULL DEFAULT '',
		reference       TEXT NOT NULL DEFAULT '',
		known_exploited BOOLEAN NOT NULL DEFAULT FALSE,
		status          TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','accepted','false_positive','resolved')),
		status_note     TEXT NOT NULL DEFAULT '',
		status_by       BIGINT REFERENCES users(id) ON DELETE SET NULL,
		issue_id        BIGINT REFERENCES issues(id) ON DELETE SET NULL,
		glpi_ticket_id  BIGINT,
		glpi_ticket_url TEXT NOT NULL DEFAULT '',
		first_seen_at   TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		last_seen_at    TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		resolved_at     TIMESTAMPTZ,
		created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		UNIQUE (source, fingerprint)
	);
	CREATE INDEX IF NOT EXISTS idx_vuln_findings_status ON vuln_findings(status, severity);
	CREATE TABLE IF NOT EXISTS vuln_finding_links (
		finding_id  BIGINT NOT NULL REFERENCES vuln_findings(id) ON DELETE CASCADE,
		entity_type TEXT NOT NULL CHECK (entity_type IN ('host','dns','service','project')),
		entity_id   BIGINT NOT NULL,
		origin      TEXT NOT NULL DEFAULT 'auto' CHECK (origin IN ('auto','manual')),
		PRIMARY KEY (finding_id, entity_type, entity_id)
	);
	CREATE INDEX IF NOT EXISTS idx_vuln_finding_links_entity ON vuln_finding_links(entity_type, entity_id);`,

	// Version 112: CVE catalog — one row per CVE id with the public NVD text
	// and a generic LLM analysis in pt-BR and en, written together. Shared by
	// every finding carrying that CVE; visible through those findings.
	`CREATE TABLE IF NOT EXISTS cve_catalog (
		cve_id       TEXT PRIMARY KEY,
		description  TEXT NOT NULL DEFAULT '',
		cvss         DOUBLE PRECISION,
		cvss_vector  TEXT NOT NULL DEFAULT '',
		cwe          TEXT NOT NULL DEFAULT '',
		published_at TIMESTAMPTZ,
		refs         TEXT NOT NULL DEFAULT '',
		analysis_pt  TEXT NOT NULL DEFAULT '',
		analysis_en  TEXT NOT NULL DEFAULT '',
		model        TEXT NOT NULL DEFAULT '',
		analyzed_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
		analyzed_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_vuln_findings_cve ON vuln_findings(cve) WHERE cve <> '';`,

	// Version 113: case-specific fix plan of a finding — an LLM plan written
	// after it explored the linked GitLab repos and host scans with tools.
	// One per finding, rewritten on regeneration. steps is the JSON list of
	// tool calls it made; repos the repo paths it was offered.
	`CREATE TABLE IF NOT EXISTS vuln_fix_plans (
		finding_id   BIGINT PRIMARY KEY REFERENCES vuln_findings(id) ON DELETE CASCADE,
		content      TEXT NOT NULL,
		steps        TEXT NOT NULL DEFAULT '[]',
		repos        TEXT NOT NULL DEFAULT '',
		model        TEXT NOT NULL DEFAULT '',
		generated_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
		generated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
	);`,

	// Version 114: clear Coolify's placeholder repo. An application deployed
	// from a Docker image / compose file reports git_repository
	// "coollabsio/coolify" (branch "main"); the sync now stores it as empty,
	// this clears the rows it already wrote.
	`UPDATE services SET git_repository = '', git_branch = ''
	WHERE lower(regexp_replace(git_repository, '(\.git)?/*$', '')) ~ '(^|[/:])coollabsio/coolify$';`,

	// Version 115: dependency inventory — the OS, runtimes and packages (with
	// versions) the SSH scan finds on each host and inside its containers
	// (internal/sshtest/deps.go), so their versions can be checked for CVEs.
	// One row per (host, container — '' for the host itself —, kind, name,
	// version). lookup says where its advisories come from (osv for distro
	// packages, nvd for upstream builds, '' for none), decided once at
	// collection. Rows are visible through their host or service, like
	// findings. dependency_advisories caches the OSV/NVD/endoflife answers.
	// vuln_findings gets the 'inventory' source for the CVEs they match.
	`ALTER TABLE vuln_findings DROP CONSTRAINT IF EXISTS vuln_findings_source_check;
	ALTER TABLE vuln_findings ADD CONSTRAINT vuln_findings_source_check CHECK (source IN ('etipi','wazuh','inventory'));
	CREATE TABLE IF NOT EXISTS dependency_inventory (
		id             BIGSERIAL PRIMARY KEY,
		host_id        BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		service_id     BIGINT REFERENCES services(id) ON DELETE SET NULL,
		container      TEXT NOT NULL DEFAULT '',
		image          TEXT NOT NULL DEFAULT '',
		image_id       TEXT NOT NULL DEFAULT '',
		kind           TEXT NOT NULL CHECK (kind IN ('os','runtime','package')),
		name           TEXT NOT NULL,
		version        TEXT NOT NULL,
		version_source TEXT NOT NULL CHECK (version_source IN ('probe','package','image_env','os_release')),
		lookup         TEXT NOT NULL DEFAULT '' CHECK (lookup IN ('','osv','nvd')),
		ecosystem      TEXT NOT NULL DEFAULT '',
		lookup_name    TEXT NOT NULL DEFAULT '',
		lookup_version TEXT NOT NULL DEFAULT '',
		eol_product    TEXT NOT NULL DEFAULT '',
		cve_count      INTEGER NOT NULL DEFAULT 0,
		max_severity   TEXT NOT NULL DEFAULT '',
		eol            BOOLEAN NOT NULL DEFAULT FALSE,
		eol_date       TEXT NOT NULL DEFAULT '',
		evaluated_at   TIMESTAMPTZ,
		first_seen_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		last_seen_at   TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		UNIQUE (host_id, container, kind, name, version)
	);
	CREATE INDEX IF NOT EXISTS idx_dependency_inventory_service ON dependency_inventory (service_id);
	CREATE INDEX IF NOT EXISTS idx_dependency_inventory_name ON dependency_inventory (lower(name));
	CREATE TABLE IF NOT EXISTS dependency_advisories (
		source     TEXT NOT NULL CHECK (source IN ('osv','nvd','eol')),
		lookup_key TEXT NOT NULL,
		data       TEXT NOT NULL DEFAULT '',
		error      TEXT NOT NULL DEFAULT '',
		fetched_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (source, lookup_key)
	);`,
	// Version 116: GitLab repos linked straight to a DNS record or host
	// (projetos keep project_gitlab_links, services their repository_url).
	// Polymorphic, so no FK: both parents are soft-deleted and reads join the
	// live row, so a restored record gets its links back.
	`CREATE TABLE IF NOT EXISTS gitlab_repo_links (
		id                BIGSERIAL PRIMARY KEY,
		entity_type       TEXT NOT NULL CHECK (entity_type IN ('dns','host')),
		entity_id         BIGINT NOT NULL,
		gitlab_project_id BIGINT NOT NULL,
		gitlab_base_url   TEXT NOT NULL,
		gitlab_path       TEXT NOT NULL,
		created_by        BIGINT REFERENCES users(id) ON DELETE SET NULL,
		created_at        TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		UNIQUE (entity_type, entity_id, gitlab_project_id, gitlab_base_url)
	);
	CREATE INDEX IF NOT EXISTS idx_gitlab_repo_links_entity ON gitlab_repo_links(entity_type, entity_id);`,
	// Version 117: Atlas databases — a catalogue of logical databases (sei_prod,
	// a Trino catalog, an Oracle service name). instance_service_id points at
	// the engine that hosts it (a services row the scan or Coolify found);
	// NULL means external, run by external_provider. Consumers are the
	// services that use the database. Databases are entidade-scoped assets,
	// can have responsáveis and hold vault secrets (scope 'database');
	// databases.users.manage gates their credentials and database users.
	`CREATE TABLE IF NOT EXISTS databases (
		id                    BIGSERIAL PRIMARY KEY,
		name                  TEXT NOT NULL,
		db_name               TEXT NOT NULL DEFAULT '',
		description           TEXT NOT NULL DEFAULT '',
		use_cases             TEXT NOT NULL DEFAULT '',
		engine                TEXT NOT NULL CHECK (engine IN ('postgres','mysql','mariadb','oracle','mssql','trino','mongodb','redis','other')),
		instance_service_id   BIGINT REFERENCES services(id) ON DELETE SET NULL,
		external_provider     TEXT NOT NULL DEFAULT '',
		host                  TEXT NOT NULL DEFAULT '',
		port                  INTEGER CHECK (port IS NULL OR (port > 0 AND port < 65536)),
		connection_mode       TEXT NOT NULL DEFAULT 'none' CHECK (connection_mode IN ('none','direct','ssh_tunnel')),
		tunnel_host_id        BIGINT REFERENCES hosts(id) ON DELETE SET NULL,
		tunnel_target         TEXT NOT NULL DEFAULT '',
		tls_mode              TEXT NOT NULL DEFAULT 'prefer' CHECK (tls_mode IN ('disable','prefer','require','verify')),
		credential_secret_id  BIGINT REFERENCES secrets(id) ON DELETE SET NULL,
		sensitivity           TEXT NOT NULL DEFAULT 'interno' CHECK (sensitivity IN ('publico','interno','pessoal','sensivel')),
		environment           TEXT NOT NULL DEFAULT 'prod' CHECK (environment IN ('prod','homolog','dev')),
		backup_policy         TEXT NOT NULL DEFAULT '',
		backup_retention_days INTEGER CHECK (backup_retention_days IS NULL OR backup_retention_days >= 0),
		last_backup_at        TIMESTAMPTZ,
		created_by            BIGINT REFERENCES users(id) ON DELETE SET NULL,
		created_at            TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at            TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		deleted_at            TIMESTAMPTZ
	);
	CREATE INDEX IF NOT EXISTS idx_databases_instance ON databases (instance_service_id);
	CREATE UNIQUE INDEX IF NOT EXISTS uq_databases_instance_dbname ON databases (instance_service_id, db_name)
		WHERE deleted_at IS NULL AND instance_service_id IS NOT NULL AND db_name <> '';
	CREATE TABLE IF NOT EXISTS database_consumer_links (
		database_id BIGINT NOT NULL REFERENCES databases(id) ON DELETE CASCADE,
		service_id  BIGINT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
		PRIMARY KEY (database_id, service_id)
	);
	CREATE INDEX IF NOT EXISTS idx_database_consumer_links_service ON database_consumer_links (service_id);
	CREATE TABLE IF NOT EXISTS database_project_links (
		database_id BIGINT NOT NULL REFERENCES databases(id) ON DELETE CASCADE,
		project_id  BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		PRIMARY KEY (database_id, project_id)
	);
	CREATE INDEX IF NOT EXISTS idx_database_project_links_project ON database_project_links (project_id);
	ALTER TABLE asset_entidades DROP CONSTRAINT IF EXISTS asset_entidades_asset_type_check;
	ALTER TABLE asset_entidades ADD CONSTRAINT asset_entidades_asset_type_check
		CHECK (asset_type IN ('host','dns','service','project','contact','tool','ssh_key','api_catalog','secret','database'));
	ALTER TABLE responsaveis DROP CONSTRAINT IF EXISTS responsaveis_entity_type_check;
	ALTER TABLE responsaveis ADD CONSTRAINT responsaveis_entity_type_check
		CHECK (entity_type IN ('host','dns','service','project','api_catalog','database'));
	ALTER TABLE secrets DROP CONSTRAINT IF EXISTS secrets_scope_check;
	ALTER TABLE secrets ADD CONSTRAINT secrets_scope_check
		CHECK (scope IN ('service','host','tool','avulso','projeto','api_catalog','database'));
	INSERT INTO permissions (code, description, category) VALUES
		('databases.users.manage', 'Set database credentials; create, rotate, disable and drop database users; reveal their passwords', 'databases')
	ON CONFLICT DO NOTHING;`,

	// Version 118: custom SSH operations — admin-written shell scripts that
	// editors run on a host from its Operações tab. {{name}} placeholders in
	// the script are filled at run time, shell-quoted. Not entidade-scoped:
	// the library is global, the host's own visibility gates each run.
	`CREATE TABLE IF NOT EXISTS ssh_custom_operations (
		id          BIGSERIAL PRIMARY KEY,
		name        TEXT NOT NULL UNIQUE,
		description TEXT NOT NULL DEFAULT '',
		script      TEXT NOT NULL,
		use_sudo    BOOLEAN NOT NULL DEFAULT FALSE,
		created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
		created_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
	);`,

	// Version 119: a host can be linked to a whole GitLab group (every repo
	// under it, subgroups included), like projetos already can. A group and a
	// repo may share a GitLab id, so kind joins the unique key; the old
	// unnamed UNIQUE constraint is dropped by lookup.
	`ALTER TABLE gitlab_repo_links ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'project';
	ALTER TABLE gitlab_repo_links DROP CONSTRAINT IF EXISTS gitlab_repo_links_kind_check;
	ALTER TABLE gitlab_repo_links ADD CONSTRAINT gitlab_repo_links_kind_check
		CHECK (kind = 'project' OR (kind = 'group' AND entity_type = 'host'));
	DO $$ DECLARE c text; BEGIN
		FOR c IN SELECT conname FROM pg_constraint WHERE conrelid = 'gitlab_repo_links'::regclass AND contype = 'u' LOOP
			EXECUTE format('ALTER TABLE gitlab_repo_links DROP CONSTRAINT %I', c);
		END LOOP;
	END $$;
	CREATE UNIQUE INDEX IF NOT EXISTS uq_gitlab_repo_links
		ON gitlab_repo_links (entity_type, entity_id, kind, gitlab_project_id, gitlab_base_url);`,

	// Version 120: a Bridge project references N Gestor projects (id + name
	// snapshot). UNIQUE(gestor_projeto_id): a Gestor project sits in one
	// Bridge project only.
	`CREATE TABLE IF NOT EXISTS project_gestor_links (
		project_id          BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		gestor_projeto_id   BIGINT NOT NULL,
		gestor_projeto_nome TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (project_id, gestor_projeto_id),
		UNIQUE (gestor_projeto_id)
	);`,

	// Version 121: one row per GitLab commit e-mail (lowercase), filled by the
	// on-demand scan. sugestao_* is only a suggestion; gestor_* is the link a
	// human sets. No CPF is ever stored.
	`CREATE TABLE IF NOT EXISTS gitlab_autores (
		id                 BIGSERIAL PRIMARY KEY,
		email              TEXT NOT NULL UNIQUE,
		nome_gitlab        TEXT NOT NULL DEFAULT '',
		commits            INT NOT NULL DEFAULT 0,
		repos              INT NOT NULL DEFAULT 0,
		visto_em           TIMESTAMPTZ,
		sugestao_pessoa_id BIGINT,
		sugestao_nome      TEXT NOT NULL DEFAULT '',
		sugestao_motivo    TEXT NOT NULL DEFAULT '',
		gestor_pessoa_id   BIGINT,
		gestor_nome        TEXT NOT NULL DEFAULT '',
		gestor_email       TEXT NOT NULL DEFAULT '',
		vinculado_por      BIGINT REFERENCES users(id) ON DELETE SET NULL,
		vinculado_em       TIMESTAMPTZ,
		ignorado           BOOLEAN NOT NULL DEFAULT FALSE,
		criado_em          TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		atualizado_em      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
	);`,

	// Version 122: when the scan last asked Gestor about an e-mail. A row with
	// no suggestion is not asked again for 7 days, so a scan doesn't repeat
	// the misses of the last one.
	`ALTER TABLE gitlab_autores ADD COLUMN IF NOT EXISTS sugestao_tentada_em TIMESTAMPTZ;`,

	// Version 123: host links the scan makes from the git remotes it finds
	// (source 'scan'). A repo the token can't see has no GitLab id, so scan
	// links carry gitlab_project_id 0 and are keyed by lowercase path: the
	// id-keyed unique index now skips id 0 and a path-keyed one covers it.
	`ALTER TABLE gitlab_repo_links ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'manual';
	ALTER TABLE gitlab_repo_links DROP CONSTRAINT IF EXISTS gitlab_repo_links_source_check;
	ALTER TABLE gitlab_repo_links ADD CONSTRAINT gitlab_repo_links_source_check CHECK (source IN ('manual','scan'));
	DROP INDEX IF EXISTS uq_gitlab_repo_links;
	CREATE UNIQUE INDEX IF NOT EXISTS uq_gitlab_repo_links
		ON gitlab_repo_links (entity_type, entity_id, kind, gitlab_project_id, gitlab_base_url) WHERE gitlab_project_id <> 0;
	CREATE UNIQUE INDEX IF NOT EXISTS uq_gitlab_repo_links_path
		ON gitlab_repo_links (entity_type, entity_id, kind, gitlab_base_url, lower(gitlab_path)) WHERE gitlab_project_id = 0;`,

	// Version 124: OS update runs (check / package / security upgrades on a
	// set of hosts) and each host's result. Kept in tables so a run's state
	// survives a restart; a run cut by one is marked interrupted at startup.
	`CREATE TABLE IF NOT EXISTS os_update_runs (
		id           BIGSERIAL PRIMARY KEY,
		kind         TEXT NOT NULL CHECK (kind IN ('check','packages','security','release')),
		reboot       BOOLEAN NOT NULL DEFAULT false,
		concurrency  INTEGER NOT NULL DEFAULT 3,
		target       TEXT NOT NULL DEFAULT '',
		status       TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running','done','cancelled','interrupted')),
		requested_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
		created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
		finished_at  TIMESTAMPTZ
	);
	CREATE TABLE IF NOT EXISTS os_update_results (
		run_id              BIGINT NOT NULL REFERENCES os_update_runs(id) ON DELETE CASCADE,
		host_id             BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		status              TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','running','success','failed','skipped')),
		reason              TEXT NOT NULL DEFAULT '',
		pkg_manager         TEXT NOT NULL DEFAULT '',
		os_before           TEXT NOT NULL DEFAULT '',
		os_after            TEXT NOT NULL DEFAULT '',
		upgradable          INTEGER,
		security_upgradable INTEGER,
		upgraded            INTEGER,
		reboot_required     BOOLEAN NOT NULL DEFAULT false,
		rebooted            BOOLEAN NOT NULL DEFAULT false,
		output              TEXT NOT NULL DEFAULT '',
		started_at          TIMESTAMPTZ,
		finished_at         TIMESTAMPTZ,
		PRIMARY KEY (run_id, host_id)
	);
	CREATE INDEX IF NOT EXISTS idx_os_update_results_host ON os_update_results (host_id, finished_at DESC);`,

	// Version 125: a run can back each host up to MinIO before touching it
	// (backup), and keep that backup after a success (keep_backup); each
	// result records its object and whether it is there, failed or deleted.
	`ALTER TABLE os_update_runs ADD COLUMN IF NOT EXISTS backup BOOLEAN NOT NULL DEFAULT false;
	ALTER TABLE os_update_runs ADD COLUMN IF NOT EXISTS keep_backup BOOLEAN NOT NULL DEFAULT false;
	ALTER TABLE os_update_results ADD COLUMN IF NOT EXISTS backup_key TEXT NOT NULL DEFAULT '';
	ALTER TABLE os_update_results ADD COLUMN IF NOT EXISTS backup_size BIGINT;
	ALTER TABLE os_update_results ADD COLUMN IF NOT EXISTS backup_status TEXT NOT NULL DEFAULT '';
	ALTER TABLE os_update_results DROP CONSTRAINT IF EXISTS os_update_results_backup_status_check;
	ALTER TABLE os_update_results ADD CONSTRAINT os_update_results_backup_status_check CHECK (backup_status IN ('','done','failed','deleted'));`,

	// Version 126: restores are runs too (kind 'restore'): which kept backup
	// (source run + host), into a review folder or over the chosen paths.
	`ALTER TABLE os_update_runs DROP CONSTRAINT IF EXISTS os_update_runs_kind_check;
	ALTER TABLE os_update_runs ADD CONSTRAINT os_update_runs_kind_check CHECK (kind IN ('check','packages','security','release','restore'));
	ALTER TABLE os_update_runs ADD COLUMN IF NOT EXISTS restore_mode TEXT NOT NULL DEFAULT '';
	ALTER TABLE os_update_runs ADD COLUMN IF NOT EXISTS restore_paths TEXT NOT NULL DEFAULT '';
	ALTER TABLE os_update_runs ADD COLUMN IF NOT EXISTS source_run_id BIGINT;
	ALTER TABLE os_update_runs ADD COLUMN IF NOT EXISTS source_host_id BIGINT;`,

	// Version 127: host backups as a feature. A host's backup profile
	// overrides the default paths (NULL = inherit); a run may override them
	// once (backup_include / backup_exclude, NULL = none) and each result
	// records the paths it actually took. Kind 'backup' backs up only.
	`CREATE TABLE IF NOT EXISTS host_backup_profiles (
		host_id    BIGINT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
		include    TEXT,
		exclude    TEXT,
		updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	ALTER TABLE os_update_runs DROP CONSTRAINT IF EXISTS os_update_runs_kind_check;
	ALTER TABLE os_update_runs ADD CONSTRAINT os_update_runs_kind_check CHECK (kind IN ('check','packages','security','release','restore','backup'));
	ALTER TABLE os_update_runs ADD COLUMN IF NOT EXISTS backup_include TEXT;
	ALTER TABLE os_update_runs ADD COLUMN IF NOT EXISTS backup_exclude TEXT;
	ALTER TABLE os_update_results ADD COLUMN IF NOT EXISTS backup_include TEXT NOT NULL DEFAULT '';
	ALTER TABLE os_update_results ADD COLUMN IF NOT EXISTS backup_exclude TEXT NOT NULL DEFAULT '';`,

	// Version 128: a release run may update the host's packages first, in
	// the same run (update, reboot if needed, then the release).
	`ALTER TABLE os_update_runs ADD COLUMN IF NOT EXISTS update_first BOOLEAN NOT NULL DEFAULT FALSE;`,

	// Version 129: each host's report of an update run: the release warnings
	// of the scan before it, dpkg's errors, what the scans before and after
	// differ by and its sites before and after (service.ReleaseReport).
	`ALTER TABLE os_update_results ADD COLUMN IF NOT EXISTS report JSONB;`,

	// Version 130: secrets the scan found on a host (host env_var rows, group
	// 'scan-…') are revealed only with hosts.secrets.reveal — editors here,
	// admins always — not by every viewer of the host.
	`INSERT INTO permissions (code, description, category) VALUES
		('hosts.secrets.reveal', 'Reveal secrets the scan found on a host', 'hosts')
	ON CONFLICT DO NOTHING;
	INSERT INTO role_permissions (role, permission) VALUES ('editor', 'hosts.secrets.reveal')
	ON CONFLICT DO NOTHING;`,

	// Version 131: each host's pinned SSH host key (authorized_keys format),
	// captured on the first successful login and checked on every dial after
	// it (service.HostKeyCheck). NULL = not pinned yet.
	`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS ssh_host_key TEXT;
	ALTER TABLE hosts ADD COLUMN IF NOT EXISTS ssh_host_key_at TIMESTAMPTZ;`,

	// Version 132: host scans are background runs too (kind 'scan'), with
	// the SSH method the caller picked ('' = each host's own).
	`ALTER TABLE os_update_runs DROP CONSTRAINT IF EXISTS os_update_runs_kind_check;
	ALTER TABLE os_update_runs ADD CONSTRAINT os_update_runs_kind_check CHECK (kind IN ('check','packages','security','release','restore','backup','scan'));
	ALTER TABLE os_update_runs ADD COLUMN IF NOT EXISTS auth_method TEXT NOT NULL DEFAULT '';`,
	// Version 133: an Atlas database row the scan created from the A5
	// DB-metadata probe (service.RecordScanDatabases) carries a "descoberto"
	// badge. Operator-made rows stay false.
	`ALTER TABLE databases ADD COLUMN IF NOT EXISTS discovered BOOLEAN NOT NULL DEFAULT FALSE;`,

	// Version 134: web routes — each proxy_pass / fastcgi_pass of a scanned
	// web server, per site name and location path, with the host and service
	// it reaches when Bridge knows them. Scan-owned: service.RecordWebDNS
	// replaces a proxy host's rows on every readable scan, and a backend's
	// scan fills its inbound rows (service.LinkInboundRoutes).
	`CREATE TABLE IF NOT EXISTS web_routes (
		proxy_host_id     BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		proxy_service_id  BIGINT REFERENCES services(id) ON DELETE SET NULL,
		server_name       TEXT NOT NULL,
		dns_id            BIGINT REFERENCES dns_records(id) ON DELETE SET NULL,
		path              TEXT NOT NULL,
		target            TEXT NOT NULL,
		target_addr       TEXT NOT NULL,
		target_port       INT NOT NULL,
		target_host_id    BIGINT REFERENCES hosts(id) ON DELETE SET NULL,
		target_service_id BIGINT REFERENCES services(id) ON DELETE SET NULL,
		PRIMARY KEY (proxy_host_id, server_name, path, target)
	);
	CREATE INDEX IF NOT EXISTS web_routes_target_addr_idx ON web_routes (target_addr);
	CREATE INDEX IF NOT EXISTS web_routes_target_host_idx ON web_routes (target_host_id);
	CREATE INDEX IF NOT EXISTS web_routes_dns_idx ON web_routes (dns_id);`,

	// Version 135: repair runs (kind 'repair'): finish what dpkg left half
	// done, list the config files to review, restart the failed units.
	`ALTER TABLE os_update_runs DROP CONSTRAINT IF EXISTS os_update_runs_kind_check;
	ALTER TABLE os_update_runs ADD CONSTRAINT os_update_runs_kind_check CHECK (kind IN ('check','packages','security','release','restore','backup','scan','repair'));`,

	// Version 136: the SSH user reaches root with no password (NOPASSWD),
	// as the host's scan found. It lets the scan's root probes and the root
	// operations run on a key-only host with no stored password.
	`ALTER TABLE hosts ADD COLUMN IF NOT EXISTS sudo_nopasswd BOOLEAN NOT NULL DEFAULT FALSE;`,

	// Version 137: files on share links. share_files is one row per stored
	// file in either direction: a 'template' Bridge hands out (item_type
	// 'file', ref_id → share_files.id; project_id puts it in a project's set)
	// or a 'submission' a guest sent back. The content is in object storage
	// under object_key, encrypted with the vault key (cipher_nonce); deleted_at
	// marks content that is gone while the row and its fingerprint stay. A
	// link with accepts_uploads takes files back, within its two caps;
	// project_id ties it to a project, whose responsible side then sees it.
	// The access log gains detail (file name, or why an attempt was refused)
	// and the actions of this flow.
	`CREATE TABLE IF NOT EXISTS share_files (
		id           BIGSERIAL PRIMARY KEY,
		kind         TEXT NOT NULL CHECK (kind IN ('template','submission')),
		project_id   BIGINT REFERENCES projects(id) ON DELETE SET NULL,
		object_key   TEXT NOT NULL UNIQUE,
		filename     TEXT NOT NULL,
		size_bytes   BIGINT NOT NULL,
		sha256       TEXT NOT NULL,
		content_type TEXT NOT NULL DEFAULT '',
		cipher_nonce BYTEA NOT NULL,
		created_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
		created_at   TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		deleted_at   TIMESTAMPTZ
	);
	CREATE INDEX IF NOT EXISTS idx_share_files_project ON share_files (project_id) WHERE deleted_at IS NULL;
	ALTER TABLE share_bundle_items DROP CONSTRAINT IF EXISTS share_bundle_items_item_type_check;
	ALTER TABLE share_bundle_items ADD CONSTRAINT share_bundle_items_item_type_check
		CHECK (item_type IN ('secret','api_doc','wiki_doc','wiki_collection','file'));
	ALTER TABLE share_bundles ADD COLUMN IF NOT EXISTS accepts_uploads BOOLEAN NOT NULL DEFAULT FALSE;
	ALTER TABLE share_bundles ADD COLUMN IF NOT EXISTS upload_max_files INTEGER NOT NULL DEFAULT 10;
	ALTER TABLE share_bundles ADD COLUMN IF NOT EXISTS upload_max_bytes BIGINT NOT NULL DEFAULT 5242880;
	ALTER TABLE share_bundles ADD COLUMN IF NOT EXISTS project_id BIGINT REFERENCES projects(id) ON DELETE SET NULL;
	CREATE INDEX IF NOT EXISTS idx_share_bundles_project ON share_bundles (project_id) WHERE project_id IS NOT NULL;
	CREATE TABLE IF NOT EXISTS share_bundle_submissions (
		id          BIGSERIAL PRIMARY KEY,
		bundle_id   BIGINT NOT NULL REFERENCES share_bundles(id) ON DELETE CASCADE,
		file_id     BIGINT NOT NULL REFERENCES share_files(id) ON DELETE RESTRICT,
		note        TEXT NOT NULL DEFAULT '',
		received_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
		remote_ip   TEXT NOT NULL DEFAULT '',
		user_agent  TEXT NOT NULL DEFAULT '',
		status      TEXT NOT NULL DEFAULT 'received' CHECK (status IN ('received','downloaded','processed','rejected')),
		status_note TEXT NOT NULL DEFAULT '',
		status_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
		status_at   TIMESTAMPTZ,
		purge_after TIMESTAMPTZ NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_share_bundle_submissions_bundle ON share_bundle_submissions (bundle_id, received_at DESC);
	ALTER TABLE share_bundle_access_log ADD COLUMN IF NOT EXISTS detail TEXT NOT NULL DEFAULT '';
	ALTER TABLE share_bundle_access_log DROP CONSTRAINT IF EXISTS share_bundle_access_log_action_check;
	ALTER TABLE share_bundle_access_log ADD CONSTRAINT share_bundle_access_log_action_check
		CHECK (action IN ('redeem','reveal','send','denied','file_download','upload','submission_download','submission_status','submission_purge'));`,

	// Version 138: a project's backlog on a share link. Item type 'issues'
	// references the project by ref_id; its filter (board columns, assignee
	// names) is JSON in the selector column, like an api_doc's selector.
	`ALTER TABLE share_bundle_items DROP CONSTRAINT IF EXISTS share_bundle_items_item_type_check;
	ALTER TABLE share_bundle_items ADD CONSTRAINT share_bundle_items_item_type_check
		CHECK (item_type IN ('secret','api_doc','wiki_doc','wiki_collection','file','issues'));`,

	// Version 139: what a name resolves to from outside the network
	// (ext_target, posted by `sshcm dns-external-scan`; ext_observed_at set
	// with an empty target = not public), and the aliases that name the
	// entry point behind a target, internal or external.
	`ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS ext_target TEXT NOT NULL DEFAULT '';
	ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS ext_observed_at TIMESTAMPTZ;
	CREATE TABLE IF NOT EXISTS dns_proxy_aliases (
		target TEXT PRIMARY KEY,
		alias  TEXT NOT NULL
	);`,

	// Version 140: a project's topology on a share link. Item type 'topology'
	// references the project by ref_id; its options (host addresses or not)
	// are JSON in the selector column, like an issues item's filter.
	`ALTER TABLE share_bundle_items DROP CONSTRAINT IF EXISTS share_bundle_items_item_type_check;
	ALTER TABLE share_bundle_items ADD CONSTRAINT share_bundle_items_item_type_check
		CHECK (item_type IN ('secret','api_doc','wiki_doc','wiki_collection','file','issues','topology'));`,

	// Version 141: where a name redirects to when the redirect leaves it
	// (another host), and what is wrong with that destination's certificate
	// ('' = fine, or not https). A visitor follows the redirect, so a name
	// with a valid certificate of its own can still end in a browser warning.
	`ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS obs_redirect TEXT NOT NULL DEFAULT '';
	ALTER TABLE dns_records ADD COLUMN IF NOT EXISTS obs_redirect_error TEXT NOT NULL DEFAULT '';`,

	// Version 142: gateway.view opens the API gateway view (APISIX routes of
	// the scanned gateway hosts); editors and admins.
	`INSERT INTO permissions (code, description, category) VALUES
		('gateway.view', 'View the API gateway', 'gateway')
	ON CONFLICT DO NOTHING;
	INSERT INTO role_permissions (role, permission) VALUES ('editor', 'gateway.view'), ('admin', 'gateway.view')
	ON CONFLICT DO NOTHING;`,

	// Version 143: the Coolify sync made a DNS record of an fqdn that was an
	// IP ("10.0.122.89"); it no longer does. Those records go to the trash
	// (recoverable there); an IP someone typed in is left alone.
	`UPDATE dns_records SET deleted_at = CURRENT_TIMESTAMP
	WHERE deleted_at IS NULL AND observacoes LIKE 'Coolify:%'
		AND domain ~ '^[0-9]{1,3}(\.[0-9]{1,3}){3}$';`,
}
