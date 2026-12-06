// Fixtures for the mock transport layer. Deterministic on purpose — no
// Math.random(), no Date.now() — so every server restart/reset produces the
// exact same data and a scoping bug is reproducible, not "worked on reload".
import type {
  Entidade,
  User,
  EnumOption,
  Host,
  Service,
  DNSRecord,
  Project,
  ApiCatalog,
  Database,
  ExternalTool,
  Offering,
  ServiceRequest,
  RequestEvent,
  Contact,
  Issue,
} from "@/lib/types";
import type { Seed } from "./db";

// ── Entidades — verbatim from internal/spec/entidades.md:11 ────────────────
// GovPI → { ETIPI, SEAD-PI, Parceiros }, SEAD-PI → { NTGD, SGA, SGP, SGI },
// Parceiros → { Trin, Syslae, Vobys }. Parents before children, like the API.

function entidades(): Entidade[] {
  const at = "2025-09-01T09:00:00Z";
  const e = (id: number, name: string, slug: string, parent_id: number | null): Entidade => ({
    id, name, slug, parent_id, description: "", created_at: at, updated_at: at,
  });
  return [
    e(1, "GovPI", "govpi", null),
    e(2, "ETIPI", "etipi", 1),
    e(3, "SEAD-PI", "sead-pi", 1),
    e(4, "Parceiros", "parceiros", 1),
    e(5, "NTGD", "ntgd", 3),
    e(6, "SGA", "sga", 3),
    e(7, "SGP", "sgp", 3),
    e(8, "SGI", "sgi", 3),
    e(9, "Trin", "trin", 4),
    e(10, "Syslae", "syslae", 4),
    e(11, "Vobys", "vobys", 4),
  ];
}

// Entidade ids for readability below.
const GOVPI = 1, ETIPI = 2, NTGD = 5, SGA = 6, SGP = 7, SGI = 8, TRIN = 9;

// ── Users. id 1 is the acting persona (__user mutates its role/entidades in
// place); ids 2-9 are static historical requesters/approvers/commenters. ──

function users(): User[] {
  const mk = (
    id: number, display_name: string, username: string, role: User["role"],
    entidadeId: number, entidadeName: string, entidadeSlug: string,
    /** Extra non-primary memberships. entidades.md:12 — "a user belongs to N
     *  entidades, at most one primary" — and toActor() unions them all into the
     *  visible scope, so a second membership genuinely widens what they see. */
    ...extra: [number, string, string][]
  ): User => ({
    id, username, display_name, role,
    auth_provider: "local",
    kind: "person",
    email: `${username}@sead.pi.gov.br`,
    permissions: [],
    external_identities: [],
    entidades: [
      { id: entidadeId, name: entidadeName, slug: entidadeSlug, is_primary: true },
      ...extra.map(([id, name, slug]) => ({ id, name, slug, is_primary: false })),
    ],
    created_at: "2025-09-15T09:00:00Z",
    updated_at: "2025-09-15T09:00:00Z",
  });
  return [
    // Two memberships on purpose: exercises the requester step's entity picker
    // and the "above sees all that below sees" union in toActor().
    // gateway.view: the one permission code the persona holds, so Atlas › Gateway shows in the nav.
    { ...mk(1, "Ana Clara Exemplo", "ana.exemplo", "editor", SGA, "SGA", "sga", [SGI, "SGI", "sgi"]), permissions: ["gateway.view"] },
    mk(2, "Bruno Exemplo Lima", "bruno.exemplo", "viewer", SGP, "SGP", "sgp"),
    mk(3, "Carla Exemplo Souza", "carla.exemplo", "editor", ETIPI, "ETIPI", "etipi"),
    mk(4, "Davi Exemplo Rocha", "davi.exemplo", "editor", GOVPI, "GovPI", "govpi"),
    mk(5, "Elisa Exemplo Moraes", "elisa.exemplo", "viewer", SGA, "SGA", "sga"),
    mk(6, "Fábio Exemplo Nunes", "fabio.exemplo", "editor", TRIN, "Trin", "trin"),
    mk(7, "Gabriela Exemplo Dias", "gabriela.exemplo", "editor", NTGD, "NTGD", "ntgd"),
    mk(8, "Heitor Exemplo Castro", "heitor.exemplo", "editor", SGI, "SGI", "sgi"),
    mk(9, "Iara Exemplo Ferraz", "iara.exemplo", "admin", GOVPI, "GovPI", "govpi"),
  ];
}

function enums(): Record<string, EnumOption[]> {
  return {
    situacao: [
      { category: "situacao", value: "active", sort_order: 1, color: "#10b981" },
      { category: "situacao", value: "maintenance", sort_order: 2, color: "#f59e0b" },
      { category: "situacao", value: "inactive", sort_order: 3, color: "#6b7280" },
    ],
    issue_priority: [
      { category: "issue_priority", value: "low", sort_order: 1, color: "#6b7280" },
      { category: "issue_priority", value: "medium", sort_order: 2, color: "#3b82f6" },
      { category: "issue_priority", value: "high", sort_order: 3, color: "#f59e0b" },
      { category: "issue_priority", value: "critical", sort_order: 4, color: "#ef4444" },
    ],
  };
}

// ── Discovery fixtures (~20 rows: hosts, services, dns, projects, apis, tools) ─

function mkHost(o: Partial<Host> & Pick<Host, "id" | "nickname" | "oficial_slug" | "hostname" | "description">): Host {
  return {
    hospedagem: "on-premise",
    tipo_maquina: "vm",
    user: "deploy",
    has_password: false,
    has_key: true,
    key_path: "~/.ssh/id_ed25519",
    port: "22",
    identities_only: "yes",
    proxy_jump: "",
    forward_agent: "no",
    setor_responsavel: "ETIPI",
    responsavel_interno: "Carla Exemplo Souza",
    contato_responsavel_interno: "carla.exemplo@sead.pi.gov.br",
    acesso_empresa_externa: false,
    empresa_responsavel: "",
    responsavel_externo: "",
    contato_responsavel_externo: "",
    recurso_cpu: "4 vCPU",
    recurso_ram: "8 GB",
    recurso_armazenamento: "100 GB SSD",
    situacao: "active",
    precisa_manutencao: false,
    preferred_auth: "key",
    observacoes: "",
    created_at: "2025-11-04T10:00:00Z",
    updated_at: "2026-06-01T10:00:00Z",
    ...o,
  };
}

function hosts(): Host[] {
  return [
    mkHost({
      id: 1, nickname: "vm-postgres-02", oficial_slug: "vm-postgres-02",
      hostname: "vm-postgres-02.exemplo.internal",
      description: "Servidor dedicado ao PostgreSQL de homologação.",
      os: { id: "ubuntu", version: "22.04", pretty: "Ubuntu 22.04.4 LTS", arch: "x86_64", eol_date: "2027-04-01", reboot_required: true },
    }),
    mkHost({
      id: 2, nickname: "srv-sga-web01", oficial_slug: "srv-sga-web01",
      hostname: "srv-sga-web01.exemplo.internal",
      description: "Servidor web do Portal do Servidor Estadual (produção).",
      setor_responsavel: "SGA", responsavel_interno: "Ana Clara Exemplo",
      contato_responsavel_interno: "ana.exemplo@sead.pi.gov.br",
      os: { id: "ubuntu", version: "22.04", pretty: "Ubuntu 22.04.5 LTS", arch: "x86_64", eol_date: "2027-04-01" },
    }),
    mkHost({
      id: 3, nickname: "vm-etipi-mon01", oficial_slug: "vm-etipi-mon01",
      hostname: "mon01.exemplo.internal",
      description: "Servidor de monitoramento Grafana/Prometheus da ETIPI.",
      os: { id: "debian", version: "12", pretty: "Debian GNU/Linux 12 (bookworm)", arch: "x86_64", eol_date: "2028-06-30" },
    }),
    mkHost({
      id: 4, nickname: "srv-ntgd-backup01", oficial_slug: "srv-ntgd-backup01",
      hostname: "backup01.exemplo.internal",
      description: "Servidor de backups incrementais do NTGD.",
      setor_responsavel: "NTGD", responsavel_interno: "Gabriela Exemplo Dias",
      contato_responsavel_interno: "gabriela.exemplo@sead.pi.gov.br",
      situacao: "maintenance", precisa_manutencao: true,
      coolify_server_uuid: "mock-coolify-backup01", // the one host with a Sentinel half
      os: { id: "ubuntu", version: "18.04", pretty: "Ubuntu 18.04.6 LTS", arch: "x86_64", eol: true, eol_date: "2023-05-31" },
    }),
    mkHost({
      id: 5, nickname: "vm-sgi-chamados01", oficial_slug: "vm-sgi-chamados01",
      hostname: "chamados01.exemplo.internal",
      description: "Hospeda a API e o worker do sistema de chamados da SGI.",
      setor_responsavel: "SGI", responsavel_interno: "Heitor Exemplo Castro",
      contato_responsavel_interno: "heitor.exemplo@sead.pi.gov.br",
    }),
    // The SEAD API gateway (APISIX): Atlas › Gateway reads its latest scan.
    mkHost({
      id: 6, nickname: "SAPASP-BI0102", oficial_slug: "sapasp-bi0102",
      hostname: "10.0.122.89",
      description: "Gateway de APIs (APISIX) e Keycloak do realm apis.",
    }),
  ];
}

function mkService(o: Partial<Service> & Pick<Service, "id" | "nickname" | "description" | "service_type" | "technology_stack" | "port">): Service {
  return {
    project_id: null,
    service_subtype: "",
    deploy_approach: "docker-compose",
    orchestrator_tool: "docker compose",
    environment: "production",
    version: "",
    orchestrator_managed: true,
    is_directly_managed: true,
    is_responsible: true,
    developed_by: "",
    is_external_dependency: false,
    external_provider: "",
    external_url: "",
    external_contact: "",
    repository_url: "",
    gitlab_url: "",
    documentation_url: "",
    source: "manual",
    discovery_kind: "",
    discovery_key: "",
    container_status: "online",
    container_id: "",
    container_name: "",
    container_image: "",
    container_ports: "",
    discovered_at: null,
    last_seen_at: null,
    created_at: "2025-11-10T10:00:00Z",
    updated_at: "2026-06-01T10:00:00Z",
    ...o,
  };
}

function services(): Service[] {
  return [
    mkService({
      id: 1, nickname: "pg-prod-01", project_id: 1,
      description: "Cluster PostgreSQL de produção da SEAD-PI, usado pelo Portal do Servidor.",
      service_type: "database", service_subtype: "relational", technology_stack: "PostgreSQL 16", port: "5432", version: "16.4",
    }),
    mkService({
      id: 2, nickname: "portal-servidor-web", project_id: 1,
      description: "Frontend do Portal do Servidor Estadual.",
      service_type: "web", technology_stack: "Next.js 15", port: "3000", version: "15.1.0",
    }),
    mkService({
      id: 3, nickname: "chamados-api", project_id: 2,
      description: "API de abertura e acompanhamento de chamados técnicos da SGI.",
      service_type: "api", technology_stack: "Go 1.23", port: "8080",
    }),
    mkService({
      id: 4, nickname: "redis-cache-etipi", project_id: 3,
      description: "Cache compartilhado dos serviços da ETIPI.",
      service_type: "cache", technology_stack: "Redis 7", port: "6379",
    }),
    mkService({
      id: 5, nickname: "keycloak-sso", project_id: 3,
      description: "Provedor de identidade único (SSO) do governo do Piauí.",
      service_type: "auth", technology_stack: "Keycloak 25", port: "8443",
    }),
    // pg-homolog-01 is the second half of the "postgres" collision: searching it
    // must surface two running databases before the Managed Postgres offering.
    mkService({
      id: 6, nickname: "pg-homolog-01", project_id: 1,
      description: "Cluster PostgreSQL de homologação do Portal do Servidor.",
      service_type: "database", service_subtype: "relational", technology_stack: "PostgreSQL 16", port: "5432", version: "16.4",
      environment: "staging",
    }),
    mkService({
      id: 7, nickname: "rabbitmq-prod", project_id: 2,
      description: "Barramento de mensageria dos serviços de chamados e notificações.",
      service_type: "messaging", technology_stack: "RabbitMQ 3.13", port: "5672",
    }),
    mkService({
      id: 8, nickname: "minio-arquivos", project_id: 1,
      description: "Armazenamento de objetos para anexos e documentos do Portal do Servidor.",
      service_type: "storage", technology_stack: "MinIO", port: "9000",
    }),
    mkService({
      id: 9, nickname: "grafana-observabilidade", project_id: 3,
      description: "Painéis de observabilidade e alertas da infraestrutura da ETIPI.",
      service_type: "monitoring", technology_stack: "Grafana 11", port: "3001",
    }),
    mkService({
      id: 10, nickname: "nginx-gateway", project_id: 3,
      description: "Proxy reverso e terminação TLS dos serviços publicados do governo.",
      service_type: "web", service_subtype: "proxy", technology_stack: "Nginx 1.27", port: "443",
    }),
  ];
}

function dns(): DNSRecord[] {
  const mk = (id: number, domain: string, has_https: boolean, situacao: string, responsavel: string): DNSRecord => ({
    id, domain, has_https, situacao, responsavel, observacoes: "",
    created_at: "2025-10-01T09:00:00Z", updated_at: "2026-05-01T09:00:00Z",
  });
  return [
    mk(1, "portal.sead.pi.gov.br", true, "active", "Carla Exemplo Souza"),
    mk(2, "chamados.sead.pi.gov.br", true, "active", "Heitor Exemplo Castro"),
    mk(3, "sso.pi.gov.br", true, "active", "Carla Exemplo Souza"),
    mk(4, "homolog.sead.pi.gov.br", false, "maintenance", "Gabriela Exemplo Dias"),
  ];
}

function projects(): Project[] {
  const mk = (id: number, name: string, description: string, setor_responsavel: string, responsavel: string): Project => ({
    id, name, description, situacao: "active", setor_responsavel, responsavel,
    tem_empresa_externa_responsavel: false, contato_empresa_responsavel: "",
    is_directly_managed: true, is_responsible: true,
    gitlab_url: "", documentation_url: "",
    created_at: "2025-09-20T09:00:00Z", updated_at: "2026-05-01T09:00:00Z",
  });
  return [
    mk(1, "Portal do Servidor Estadual", "Portal unificado de serviços para servidores públicos do Piauí.", "SGA", "Ana Clara Exemplo"),
    mk(2, "Modernização do Sistema de Chamados", "Reescrita do sistema de chamados técnicos da SGI.", "SGI", "Heitor Exemplo Castro"),
    mk(3, "Migração de Infraestrutura para Contêineres", "Migração gradual dos serviços legados da ETIPI para orquestração em contêineres.", "ETIPI", "Carla Exemplo Souza"),
  ];
}

function apiCatalogs(): ApiCatalog[] {
  const mk = (o: Partial<ApiCatalog> & Pick<ApiCatalog, "id" | "name" | "description" | "title">): ApiCatalog => ({
    service_ids: [], project_ids: [], urls: [], key_management: "none", scope_prefix: "",
    source_type: "upload", spec_version: "3.0.0", spec_hash: "",
    version_label: "v1.0.0", owner_user_id: 3, created_by: 3,
    created_at: "2025-12-01T09:00:00Z", updated_at: "2026-04-01T09:00:00Z", operation_count: 0,
    ...o,
  });
  return [
    mk({ id: 1, project_ids: [1], name: "API do Portal do Servidor", title: "Portal do Servidor API", description: "Endpoints REST usados pelo frontend do Portal do Servidor.", version_label: "v1.3.0" }),
    mk({ id: 2, name: "API de Chamados SGI", title: "Chamados SGI API", description: "Integração de abertura e consulta de chamados técnicos.", version_label: "v2.0.0" }),
    mk({ id: 3, name: "Gestor", title: "Gestor API", description: "API do Gestor de projetos da SEAD, publicada no gateway.", base_url: "https://api.sead.pi.gov.br/gestor", key_management: "keycloak" }),
  ];
}

function databases(): Database[] {
  const mk = (o: Partial<Database> & Pick<Database, "id" | "name" | "engine">): Database => ({
    db_name: "", description: "", use_cases: "", instance_service_id: null, external_provider: "", host: "", port: null,
    connection_mode: "none", tunnel_host_id: null, tunnel_target: "", tls_mode: "prefer", has_credential: false, discovered: false,
    sensitivity: "interno", environment: "prod", backup_policy: "", backup_retention_days: null, last_backup_at: null,
    created_by: 3, created_at: "2026-08-01T09:00:00Z", updated_at: "2026-10-01T09:00:00Z", consumer_service_ids: [], project_ids: [],
    entidades: { creator_entidade_id: null, responsible_entidade_ids: [], is_global: true }, responsaveis: [],
    ...o,
  });
  const pg = { id: 1, nickname: "pg-prod-01", service_subtype: "relational", container_name: "pg-prod-01", container_image: "postgres:16",
    container_status: "online", port: "5432", host_id: 1, host_nickname: "vm-postgres-02", host_slug: "vm-postgres-02" };
  return [
    mk({ id: 1, name: "Portal do Servidor", db_name: "portal_prod", engine: "postgres", instance_service_id: 1, instance: pg,
      description: "Cadastro funcional e contracheques servidos pelo Portal do Servidor.", sensitivity: "sensivel",
      connection_mode: "ssh_tunnel", tunnel_host_id: 1, has_credential: true, backup_policy: "pg_dump diário para o MinIO",
      backup_retention_days: 30, last_backup_at: "2026-10-22T03:00:00Z", consumer_service_ids: [2], project_ids: [1] }),
    mk({ id: 2, name: "Keycloak", db_name: "keycloak", engine: "postgres", instance_service_id: 1, instance: pg,
      sensitivity: "pessoal", consumer_service_ids: [5], project_ids: [3], discovered: true,
      scan_logins: [{ host_id: 1, host_nickname: "vm-postgres-02", host_slug: "vm-postgres-02", detector: "dotenv", path: "/opt/keycloak/.env", user: "keycloak", db_name: "keycloak" }] }),
    mk({ id: 3, name: "Lakehouse (Iceberg)", db_name: "iceberg", engine: "trino", external_provider: "Trino SEAD", host: "trino.sead.pi.gov.br", port: 443,
      description: "Camadas bronze, silver e gold do lakehouse.", environment: "prod", backup_policy: "Snapshots do Iceberg" }),
    mk({ id: 4, name: "SIAPE", db_name: "SIAPE", engine: "oracle", external_provider: "SERPRO", sensitivity: "sensivel",
      description: "Folha de pagamento federal, lida pelo catálogo siape do Trino." }),
  ];
}

function tools(): ExternalTool[] {
  return [
    {
      id: 1, name: "Grafana ETIPI", description: "Dashboards de observabilidade da infraestrutura da ETIPI.",
      url: "https://mon01.exemplo.internal/grafana", icon: "chart-bar", embed_enabled: true, sort_order: 1,
      service_id: null, dns_id: null, source: "manual", has_credentials: false,
      created_at: "2025-12-05T09:00:00Z", updated_at: "2026-03-01T09:00:00Z",
    },
  ];
}

// ── The new module: offerings ───────────────────────────────────────────

function offerings(): Offering[] {
  const at = (d: string) => d;
  return [
    {
      id: 1, slug: "provisionamento-vm", name: "Provisionamento de Máquina Virtual",
      category: "Infraestrutura", description: "Solicita uma nova máquina virtual dimensionada conforme a necessidade do projeto.",
      request_type: "vm", approver_entidade_id: ETIPI, glpi_mode: "always", is_active: true, sort_order: 1,
      created_at: at("2026-01-05T09:00:00Z"), updated_at: at("2026-01-05T09:00:00Z"),
      use_cases: ["Subir um sistema novo em produção", "Ambiente isolado para teste de carga", "Migrar aplicação de servidor legado"],
      templates: [
        {
          key: "api-frontend", name_pt: "API + frontend, poucos usuários", name_en: "API + frontend, few users",
          summary_pt: "Uma API (FastAPI/Go) e um frontend para até ~50 pessoas. Porte equivalente a um t3.medium.",
          summary_en: "One API (FastAPI/Go) plus a frontend for up to ~50 people. Comparable to a t3.medium.",
          values: { vcpu: 2, ram_gb: 4, sistema_operacional: "Ubuntu 24.04 LTS" },
        },
        {
          key: "app-com-banco", name_pt: "Aplicação com banco no mesmo host", name_en: "App with a co-located database",
          summary_pt: "Sistema interno com PostgreSQL local e uso diário constante. Equivalente a um t3.large.",
          summary_en: "Internal system with a local PostgreSQL and steady daily use. Comparable to a t3.large.",
          values: { vcpu: 4, ram_gb: 8, sistema_operacional: "Ubuntu 24.04 LTS" },
        },
        {
          key: "processamento-lote", name_pt: "Processamento em lote e relatórios", name_en: "Batch processing and reports",
          summary_pt: "Cargas noturnas, ETL e relatórios pesados. Equivalente a um m5.2xlarge.",
          summary_en: "Overnight jobs, ETL and heavy reporting. Comparable to an m5.2xlarge.",
          values: { vcpu: 8, ram_gb: 32, sistema_operacional: "Rocky Linux 9" },
        },
      ],
      form_schema: { fields: [
        { key: "ambiente", type: "select", label_pt: "Ambiente", label_en: "Environment", required: true, options: ["Produção", "Homologação", "Desenvolvimento"] },
        { key: "vcpu", type: "number", label_pt: "vCPUs", label_en: "vCPUs", required: true, min: 1, max: 64, placeholder_pt: "4", placeholder_en: "4" },
        { key: "ram_gb", type: "number", label_pt: "RAM (GB)", label_en: "RAM (GB)", required: true, min: 1, max: 256, placeholder_pt: "8", placeholder_en: "8" },
        { key: "sistema_operacional", type: "select", label_pt: "Sistema operacional", label_en: "Operating system", required: true, options: ["Ubuntu 24.04 LTS", "Rocky Linux 9", "Debian 12"] },
        // Only asked for when the answer above makes it matter.
        { key: "justificativa_producao", type: "textarea", label_pt: "Justificativa para produção", label_en: "Production justification", required: true, max_length: 600, depends_on: { key: "ambiente", equals: ["Produção"] }, help_pt: "Produção exige aprovação da ETIPI; descreva o impacto se não for provisionado.", help_en: "Production needs ETIPI approval; describe the impact of not provisioning it.", placeholder_pt: "Sem este ambiente a folha de setembro não é publicada no prazo.", placeholder_en: "Without this environment the September payroll misses its deadline." },
      ] },
    },
    {
      id: 2, slug: "registro-subdominio", name: "Registro de Subdomínio",
      category: "Rede", description: "Solicita o registro de um novo subdomínio sob os domínios do governo.",
      request_type: "dns", approver_entidade_id: ETIPI, glpi_mode: "inherit", is_active: true, sort_order: 2,
      created_at: at("2026-01-06T09:00:00Z"), updated_at: at("2026-01-06T09:00:00Z"),
      use_cases: ["Publicar um novo portal", "Apontar um subdomínio para o balanceador", "Validar domínio para emissão de certificado"],
      form_schema: { fields: [
        { key: "subdominio", type: "text", label_pt: "Subdomínio desejado", label_en: "Desired subdomain", required: true, max_length: 80, placeholder_pt: "portal.sead.pi.gov.br", placeholder_en: "portal.sead.pi.gov.br", pattern: "^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$", pattern_hint_pt: "minúsculas, números, hífen e ponto", pattern_hint_en: "lowercase, digits, hyphen and dot" },
        { key: "escopo", type: "select", label_pt: "Quem precisa resolver este nome?", label_en: "Who needs to resolve this name?", required: true, options: ["Interno (apenas rede do governo)", "Externo (internet pública)", "Ambos"], help_pt: "Interno atende sistemas administrativos; externo é para o cidadão. Na dúvida, escolha Ambos e a equipe ajusta.", help_en: "Internal serves administrative systems; external is citizen-facing. If unsure pick Both and the team adjusts." },
      ] },
    },
    {
      id: 3, slug: "conta-sistema-corporativo", name: "Conta de Acesso ao Sistema Corporativo",
      category: "Acessos", description: "Solicita uma conta de acesso a um sistema corporativo já em produção.",
      request_type: "account", approver_entidade_id: NTGD, glpi_mode: "never", is_active: true, sort_order: 3,
      created_at: at("2026-01-08T09:00:00Z"), updated_at: at("2026-01-08T09:00:00Z"),
      use_cases: ["Servidor recém-empossado", "Acesso temporário para auditoria", "Mudança de setor ou de função"],
      form_schema: { fields: [
        { key: "justificativa", type: "textarea", label_pt: "Justificativa de acesso", label_en: "Access justification", required: true, max_length: 500 },
        { key: "acesso_administrativo", type: "checkbox", label_pt: "Necessita acesso administrativo?", label_en: "Needs administrative access?", required: false },
      ] },
    },
    {
      id: 4, slug: "vinculo-servico-host", name: "Vínculo de Serviço a Host Existente",
      category: "Infraestrutura", description: "Vincula um serviço já catalogado a um host existente no inventário.",
      request_type: "service", approver_entidade_id: ETIPI, glpi_mode: "inherit", is_active: true, sort_order: 4,
      created_at: at("2026-01-10T09:00:00Z"), updated_at: at("2026-01-10T09:00:00Z"),
      use_cases: ["Registrar serviço já em execução", "Corrigir o inventário após uma migração"],
      form_schema: { fields: [
        { key: "host_alvo", type: "asset_ref", asset_type: "host", label_pt: "Host de destino", label_en: "Target host", required: true },
        { key: "porta", type: "text", label_pt: "Porta do serviço", label_en: "Service port", required: false },
      ] },
    },
    {
      id: 5, slug: "melhoria-sistema", name: "Solicitação de Melhoria em Sistema",
      category: "Desenvolvimento", description: "Solicita uma melhoria ou nova funcionalidade em um sistema já existente.",
      request_type: "feature", approver_entidade_id: SGP, glpi_mode: "never", is_active: true, sort_order: 5,
      created_at: at("2026-01-12T09:00:00Z"), updated_at: at("2026-01-12T09:00:00Z"),
      use_cases: ["Novo relatório ou exportação", "Ajuste em regra de negócio", "Integração com sistema de outro órgão"],
      form_schema: { fields: [
        { key: "descricao", type: "textarea", label_pt: "Descrição da melhoria", label_en: "Improvement description", required: true, max_length: 1000 },
        { key: "data_desejada", type: "date", label_pt: "Data desejada para entrega", label_en: "Desired delivery date", required: false },
        { key: "modulos_afetados", type: "tags", label_pt: "Módulos afetados", label_en: "Affected modules", required: false },
      ] },
    },
    {
      id: 6, slug: "token-integracao-api", name: "Emissão de Token de Integração API",
      category: "Integrações", description: "Solicita a emissão de um token para consumo de APIs internas.",
      request_type: "api_token", approver_entidade_id: ETIPI, glpi_mode: "always", is_active: true, sort_order: 6,
      created_at: at("2026-01-14T09:00:00Z"), updated_at: at("2026-01-14T09:00:00Z"),
      use_cases: ["Consumir a API de chamados", "Integrar sistema de terceiro", "Rotacionar credencial vencida"],
      form_schema: { fields: [
        { key: "nome_integracao", type: "text", label_pt: "Nome da integração", label_en: "Integration name", required: true, max_length: 120, placeholder_pt: "Folha de Pagamento × Portal do Servidor", placeholder_en: "Payroll × Portal do Servidor" },
        { key: "escopo", type: "select", label_pt: "Escopo de acesso", label_en: "Access scope", required: true, options: ["Leitura", "Leitura e escrita", "Administrativo"] },
      ] },
    },
    {
      id: 7, slug: "suporte-tecnico-especializado", name: "Suporte Técnico Especializado",
      category: "Suporte", description: "Abre uma solicitação de suporte técnico especializado para um sistema ou serviço.",
      request_type: "support", approver_entidade_id: SGI, glpi_mode: "always", is_active: true, sort_order: 7,
      created_at: at("2026-01-16T09:00:00Z"), updated_at: at("2026-01-16T09:00:00Z"),
      use_cases: ["Lentidão em produção", "Erro intermitente sem causa clara", "Dúvida de configuração de ambiente"],
      form_schema: { fields: [
        { key: "descricao_problema", type: "textarea", label_pt: "Descrição do problema", label_en: "Problem description", required: true, max_length: 800, placeholder_pt: "O que acontece, desde quando, e o que já foi tentado.", placeholder_en: "What happens, since when, and what has already been tried." },
        { key: "urgencia", type: "select", label_pt: "Urgência", label_en: "Urgency", required: true, options: ["Baixa", "Média", "Alta", "Crítica"] },
      ] },
    },
    // Deliberate near-collision with service "pg-prod-01" (technology_stack
    // "PostgreSQL 16") and host "vm-postgres-02" — searching "postgres" must
    // return hits from both the offering group and the asset group.
    {
      id: 8, slug: "managed-postgres", name: "Managed Postgres",
      category: "Infraestrutura", description: "Provisionamento de um banco de dados PostgreSQL gerenciado, com backups automáticos.",
      request_type: "service", approver_entidade_id: NTGD, glpi_mode: "inherit", is_active: true, sort_order: 8,
      created_at: at("2026-01-18T09:00:00Z"), updated_at: at("2026-01-18T09:00:00Z"),
      use_cases: ["Banco para um sistema novo", "Separar produção de homologação", "Sair de um banco auto-hospedado"],
      form_schema: { fields: [
        { key: "plano", type: "select", label_pt: "Plano do banco", label_en: "Database plan", required: true, options: ["Standard - 2 vCPU / 8GB", "Performance - 4 vCPU / 16GB"] },
        { key: "armazenamento_gb", type: "number", label_pt: "Armazenamento (GB)", label_en: "Storage (GB)", required: true, min: 10, max: 4096 },
        { key: "nome_banco", type: "text", label_pt: "Nome do banco de dados", label_en: "Database name", required: true, max_length: 60, placeholder_pt: "portal_servidor", placeholder_en: "portal_servidor", pattern: "^[a-z][a-z0-9_]*$", pattern_hint_pt: "começa com letra; minúsculas, números e _", pattern_hint_en: "starts with a letter; lowercase, digits and _" },
      ] },
    },
    // Breadth added for the checkpoint demo. Two of these deliberately overlap
    // the inventory the way "Managed Postgres" overlaps pg-prod-01: searching
    // "banco" or "homologa" must return offerings AND existing assets, which is
    // the entire point of the discovery page.
    {
      id: 9, slug: "certificado-ssl", name: "Certificado SSL/TLS",
      category: "Rede", description: "Emissão ou renovação de certificado SSL/TLS para um domínio do governo.",
      request_type: "service", approver_entidade_id: ETIPI, glpi_mode: "always", is_active: true, sort_order: 9,
      created_at: at("2026-02-02T09:00:00Z"), updated_at: at("2026-02-02T09:00:00Z"),
      use_cases: ["Publicar um site em HTTPS", "Renovar certificado a vencer", "Cobrir vários subdomínios de uma vez"],
      form_schema: { fields: [
        { key: "dominio", type: "text", label_pt: "Domínio", label_en: "Domain", required: true, max_length: 120, placeholder_pt: "portal.sead.pi.gov.br", placeholder_en: "portal.sead.pi.gov.br" },
        { key: "tipo_certificado", type: "select", label_pt: "Tipo de certificado", label_en: "Certificate type", required: true, options: ["Simples", "Wildcard", "SAN (múltiplos domínios)"] },
        { key: "dominios_adicionais", type: "tags", label_pt: "Domínios adicionais", label_en: "Additional domains", required: true, depends_on: { key: "tipo_certificado", equals: ["SAN (múltiplos domínios)"] }, help_pt: "Um por vez; o domínio principal acima já está incluído.", help_en: "One at a time; the primary domain above is already included." },
        { key: "gestao_certificado", type: "select", label_pt: "Como o certificado será gerenciado?", label_en: "How will the certificate be managed?", required: true, options: ["Auto-gerenciado (renovação automática)", "Emitido e instalado pela equipe"], help_pt: "Auto-gerenciado renova sozinho a cada 90 dias, sem chamado. Exige que a aplicação já esteja no ar.", help_en: "Self-managed renews itself every 90 days with no ticket. Requires the application to already be live." },
        { key: "porta_aplicacao", type: "number", label_pt: "Porta em que a aplicação já responde", label_en: "Port the application already answers on", required: true, min: 1, max: 65535, placeholder_pt: "443", placeholder_en: "443", depends_on: { key: "gestao_certificado", equals: ["Auto-gerenciado (renovação automática)"] }, help_pt: "A validação automática acessa o domínio pela internet antes de emitir. Se a aplicação ainda não estiver publicada e respondendo, a emissão falha — publique primeiro, depois solicite.", help_en: "Automatic validation reaches the domain over the internet before issuing. If the application is not published and answering yet, issuance fails — publish first, then request." },
        { key: "renovacao", type: "checkbox", label_pt: "É uma renovação?", label_en: "Is this a renewal?", required: false },
      ] },
    },
    {
      id: 10, slug: "backup-agendado", name: "Backup Agendado",
      category: "Infraestrutura", description: "Configura uma rotina de backup automático para um host ou serviço já existente.",
      request_type: "service", approver_entidade_id: NTGD, glpi_mode: "inherit", is_active: true, sort_order: 10,
      created_at: at("2026-02-04T09:00:00Z"), updated_at: at("2026-02-04T09:00:00Z"),
      use_cases: ["Proteger um banco de produção", "Atender exigência de auditoria", "Retenção extra antes de migrar"],
      form_schema: { fields: [
        { key: "host_alvo", type: "asset_ref", asset_type: "host", label_pt: "Host de destino", label_en: "Target host", required: true },
        { key: "frequencia", type: "select", label_pt: "Frequência", label_en: "Frequency", required: true, options: ["Diário", "Semanal", "Mensal"] },
        { key: "retencao_dias", type: "number", label_pt: "Retenção (dias)", label_en: "Retention (days)", required: true, min: 1, max: 3650 },
      ] },
    },
    {
      id: 11, slug: "ambiente-homologacao", name: "Ambiente de Homologação",
      category: "Infraestrutura", description: "Provisiona um ambiente completo de homologação para um projeto já cadastrado.",
      request_type: "vm", approver_entidade_id: ETIPI, glpi_mode: "always", is_active: true, sort_order: 11,
      created_at: at("2026-02-06T09:00:00Z"), updated_at: at("2026-02-06T09:00:00Z"),
      use_cases: ["Validar uma entrega antes da produção", "Treinar usuários sem risco", "Teste integrado entre órgãos"],
      form_schema: { fields: [
        { key: "projeto", type: "asset_ref", asset_type: "project", label_pt: "Projeto", label_en: "Project", required: true },
        { key: "porte", type: "select", label_pt: "Porte do ambiente", label_en: "Environment size", required: true, options: ["Pequeno - 2 vCPU / 4GB", "Médio - 4 vCPU / 8GB", "Grande - 8 vCPU / 16GB"] },
        { key: "data_limite", type: "date", label_pt: "Data limite para disponibilização", label_en: "Needed by", required: false },
      ] },
    },
    {
      id: 12, slug: "acesso-vpn", name: "Acesso VPN",
      category: "Acessos", description: "Solicita acesso à VPN corporativa para trabalho remoto ou manutenção de servidores.",
      request_type: "account", approver_entidade_id: NTGD, glpi_mode: "never", is_active: true, sort_order: 12,
      created_at: at("2026-02-09T09:00:00Z"), updated_at: at("2026-02-09T09:00:00Z"),
      use_cases: ["Trabalho remoto continuado", "Manutenção fora do horário", "Fornecedor com acesso por prazo"],
      form_schema: { fields: [
        { key: "justificativa", type: "textarea", label_pt: "Justificativa", label_en: "Justification", required: true, max_length: 500 },
        { key: "prazo", type: "select", label_pt: "Prazo de acesso", label_en: "Access period", required: true, options: ["30 dias", "90 dias", "180 dias", "Permanente"] },
        { key: "equipamento_proprio", type: "checkbox", label_pt: "Utilizará equipamento próprio?", label_en: "Will use a personal device?", required: false },
      ] },
    },
    {
      id: 13, slug: "banco-gerenciado-mysql", name: "Banco de Dados Gerenciado (MySQL)",
      category: "Infraestrutura", description: "Provisionamento de um banco MySQL/MariaDB gerenciado, com backups automáticos.",
      request_type: "service", approver_entidade_id: NTGD, glpi_mode: "inherit", is_active: true, sort_order: 13,
      created_at: at("2026-02-11T09:00:00Z"), updated_at: at("2026-02-11T09:00:00Z"),
      use_cases: ["Sistema legado que exige MySQL", "Migrar de instância própria", "Separar carga de leitura"],
      form_schema: { fields: [
        { key: "plano", type: "select", label_pt: "Plano do banco", label_en: "Database plan", required: true, options: ["Standard - 2 vCPU / 8GB", "Performance - 4 vCPU / 16GB"] },
        { key: "armazenamento_gb", type: "number", label_pt: "Armazenamento (GB)", label_en: "Storage (GB)", required: true, min: 10, max: 4096 },
        { key: "nome_banco", type: "text", label_pt: "Nome do banco de dados", label_en: "Database name", required: true, max_length: 60, placeholder_pt: "portal_servidor", placeholder_en: "portal_servidor", pattern: "^[a-z][a-z0-9_]*$", pattern_hint_pt: "começa com letra; minúsculas, números e _", pattern_hint_en: "starts with a letter; lowercase, digits and _" },
      ] },
    },
    {
      id: 14, slug: "publicacao-api-barramento", name: "Publicação de API no Barramento",
      category: "Integrações", description: "Publica uma API já catalogada no barramento de integração do estado.",
      request_type: "api_token", approver_entidade_id: SGI, glpi_mode: "always", is_active: true, sort_order: 14,
      created_at: at("2026-02-13T09:00:00Z"), updated_at: at("2026-02-13T09:00:00Z"),
      use_cases: ["Expor dados para outro órgão", "Padronizar uma integração existente", "Controlar consumo por chave"],
      form_schema: { fields: [
        { key: "api", type: "asset_ref", asset_type: "api_catalog", label_pt: "API a publicar", label_en: "API to publish", required: true },
        { key: "ambiente", type: "select", label_pt: "Ambiente", label_en: "Environment", required: true, options: ["Homologação", "Produção"] },
        { key: "consumidores", type: "tags", label_pt: "Órgãos consumidores", label_en: "Consuming agencies", required: false },
      ] },
    },
    // The catch-all. /catalog surfaces this as "Solicitação Avulsa" in the
    // header and in the offerings empty state, so a user whose need is not in
    // the catalog still has a way in. Deliberately a normal offering rather
    // than a request with a null offering_id: the plan's ruling is one state
    // machine and no special case, and modelling the escape hatch as data
    // means an admin can reword it later without a migration.
    {
      id: 15, slug: "solicitacao-avulsa", name: "Solicitação Avulsa",
      category: "Geral", description: "Para o que não está no catálogo. Descreva o que precisa e a equipe encaminha para o time certo.",
      request_type: "support", approver_entidade_id: ETIPI, glpi_mode: "always", is_active: true, sort_order: 99,
      created_at: at("2026-02-16T09:00:00Z"), updated_at: at("2026-02-16T09:00:00Z"),
      use_cases: ["Preciso de algo que não está listado", "Não sei qual oferta se aplica", "Pedido que envolve mais de uma equipe"],
      form_schema: { fields: [
        { key: "descricao", type: "textarea", label_pt: "O que você precisa?", label_en: "What do you need?", required: true, max_length: 1000, help_pt: "Descreva o resultado esperado, não a solução técnica.", help_en: "Describe the outcome you need, not the technical solution.", placeholder_pt: "A equipe de planejamento precisa consultar os indicadores do Portal todo mês.", placeholder_en: "The planning team needs to review Portal indicators every month." },
        { key: "justificativa", type: "textarea", label_pt: "Por que é necessário?", label_en: "Why is it needed?", required: false, max_length: 500 },
        { key: "prazo_desejado", type: "date", label_pt: "Prazo desejado", label_en: "Needed by", required: false },
      ] },
    },
  ];
}

// ── Service requests + events ───────────────────────────────────────────
// Row shape kept close to the DB: only id, offering_id, title, status,
// requester_user_id/entidade_id and the GLPI/fulfillment fields vary per
// row; everything else defaults sanely. offering_name/requester_name/
// entidade_name are display-only joins — computed on read (see
// db.ts#hydrateRequest), never stored here.

type Req = Partial<ServiceRequest> &
  Pick<ServiceRequest, "id" | "offering_id" | "title" | "status" | "requester_user_id" | "created_at" | "updated_at">;

function mkRequest(offeringsBySlug: Map<number, Offering>, r: Req): ServiceRequest {
  const offering = offeringsBySlug.get(r.offering_id)!;
  return {
    priority: "medium",
    form_data: {},
    form_schema_snapshot: offering.form_schema,
    requester_entidade_id: null,
    assignee_user_id: null,
    decided_by_user_id: null,
    decided_at: null,
    delivered_by_user_id: null,
    delivered_at: null,
    fulfilled_asset_type: "",
    fulfilled_asset_id: null,
    external_source: "",
    external_ref: "",
    external_url: "",
    cached_title: "",
    cached_status: "",
    cached_at: null,
    ...r,
  };
}

function requests(offeringList: Offering[]): ServiceRequest[] {
  const byId = new Map(offeringList.map((o) => [o.id, o]));
  const R = (r: Req) => mkRequest(byId, r);
  return [
    // The cross-branch star: created by SGA, offering's approver is ETIPI —
    // ETIPI is a sibling of SEAD-PI, not an ancestor of SGA.
    R({
      id: 1, offering_id: 1, title: "Provisionamento de VM para homologação do Portal do Servidor",
      status: "under_review", priority: "high", requester_user_id: 5, requester_entidade_id: SGA,
      form_data: { ambiente: "Homologação", vcpu: 4, ram_gb: 8, sistema_operacional: "Ubuntu 24.04 LTS" },
      created_at: "2026-08-10T13:20:00Z", updated_at: "2026-08-11T09:00:00Z",
    }),
    R({
      id: 2, offering_id: 2, title: "Registro de subdomínio homolog.sead.pi.gov.br",
      status: "delivered", priority: "medium", requester_user_id: 1, requester_entidade_id: SGA,
      form_data: { subdominio: "homolog.sead.pi.gov.br", tipo_registro: "A" },
      external_source: "glpi", external_ref: "GLPI-15820", external_url: "https://glpi.pi.gov.br/tickets/15820",
      cached_title: "Registro DNS - homolog.sead", cached_status: "Solucionado", cached_at: "2026-02-06T16:00:00Z",
      delivered_by_user_id: 3, delivered_at: "2026-02-06T16:00:00Z",
      decided_by_user_id: 3, decided_at: "2026-02-04T10:00:00Z",
      fulfilled_asset_type: "dns", fulfilled_asset_id: 4,
      created_at: "2026-02-03T08:30:00Z", updated_at: "2026-02-06T16:00:00Z",
    }),
    R({
      id: 3, offering_id: 3, title: "Acesso administrativo ao sistema de chamados",
      status: "approved", priority: "medium", requester_user_id: 8, requester_entidade_id: SGI,
      form_data: { justificativa: "Atuação como administradora do módulo de chamados da SGI.", acesso_administrativo: true },
      decided_by_user_id: 7, decided_at: "2026-05-13T11:00:00Z",
      created_at: "2026-05-11T14:00:00Z", updated_at: "2026-05-13T11:00:00Z",
    }),
    R({
      id: 4, offering_id: 4, title: "Vincular novo serviço de cache ao host mon01.exemplo",
      status: "in_progress", priority: "low", requester_user_id: 3, requester_entidade_id: ETIPI,
      form_data: { host_alvo: 3, porta: "6380" },
      assignee_user_id: 3, decided_by_user_id: 3, decided_at: "2026-06-03T09:00:00Z",
      created_at: "2026-06-01T09:10:00Z", updated_at: "2026-06-04T10:00:00Z",
    }),
    R({
      id: 5, offering_id: 5, title: "Melhoria: exportação de relatórios em PDF no Portal do Servidor",
      status: "submitted", priority: "medium", requester_user_id: 1, requester_entidade_id: SGA,
      form_data: { descricao: "Permitir exportar o extrato funcional em PDF diretamente do Portal.", modulos_afetados: ["portal", "relatorios"] },
      created_at: "2026-08-20T10:15:00Z", updated_at: "2026-08-20T10:15:00Z",
    }),
    R({
      id: 6, offering_id: 6, title: "Token de integração com o barramento de dados do Estado",
      status: "delivered", priority: "high", requester_user_id: 3, requester_entidade_id: ETIPI,
      form_data: { nome_integracao: "barramento-estadual", escopo: "Leitura e escrita" },
      external_source: "glpi", external_ref: "GLPI-14290", external_url: "https://glpi.pi.gov.br/tickets/14290",
      cached_title: "Emissão token API barramento", cached_status: "Fechado", cached_at: "2026-01-20T15:00:00Z",
      delivered_by_user_id: 3, delivered_at: "2026-01-20T15:00:00Z",
      decided_by_user_id: 3, decided_at: "2026-01-17T09:00:00Z",
      created_at: "2026-01-15T08:00:00Z", updated_at: "2026-01-20T15:00:00Z",
    }),
    R({
      id: 7, offering_id: 7, title: "Instabilidade no sistema de chamados durante pico de acesso",
      status: "rejected", priority: "critical", requester_user_id: 2, requester_entidade_id: SGP,
      form_data: { descricao_problema: "Sistema de chamados apresenta lentidão extrema entre 8h e 9h.", urgencia: "Crítica" },
      decided_by_user_id: 8, decided_at: "2026-03-04T09:00:00Z",
      created_at: "2026-03-02T08:00:00Z", updated_at: "2026-03-04T09:00:00Z",
    }),
    R({
      id: 8, offering_id: 8, title: "Provisionamento de banco gerenciado para o módulo de Folha de Pagamento",
      status: "needs_info", priority: "high", requester_user_id: 7, requester_entidade_id: NTGD,
      form_data: { plano: "Performance - 4 vCPU / 16GB", armazenamento_gb: 200, nome_banco: "folha_pagamento" },
      created_at: "2026-07-22T09:00:00Z", updated_at: "2026-07-24T11:00:00Z",
    }),
    R({
      id: 9, offering_id: 1, title: "VM para testes de carga do sistema de chamados",
      status: "cancelled", priority: "low", requester_user_id: 8, requester_entidade_id: SGI,
      form_data: { ambiente: "Desenvolvimento", vcpu: 2, ram_gb: 4, sistema_operacional: "Debian 12" },
      created_at: "2026-04-09T10:00:00Z", updated_at: "2026-04-10T09:00:00Z",
    }),
    R({
      id: 10, offering_id: 2, title: "Registro de subdomínio sso.pi.gov.br",
      status: "delivered", priority: "medium", requester_user_id: 3, requester_entidade_id: ETIPI,
      form_data: { subdominio: "sso.pi.gov.br", tipo_registro: "A" },
      delivered_by_user_id: 3, delivered_at: "2026-01-08T14:00:00Z",
      decided_by_user_id: 3, decided_at: "2026-01-06T10:00:00Z",
      fulfilled_asset_type: "dns", fulfilled_asset_id: 3,
      created_at: "2026-01-05T09:00:00Z", updated_at: "2026-01-08T14:00:00Z",
    }),
    R({
      id: 11, offering_id: 3, title: "Conta de acesso ao sistema corporativo para nova servidora da SGP",
      status: "submitted", priority: "medium", requester_user_id: 2, requester_entidade_id: SGP,
      form_data: { justificativa: "Nova servidora lotada na SGP precisa de acesso ao sistema de protocolo.", acesso_administrativo: false },
      created_at: "2026-08-24T09:30:00Z", updated_at: "2026-08-24T09:30:00Z",
    }),
    R({
      id: 12, offering_id: 4, title: "Vincular serviço Keycloak ao host srv-sga-web01",
      status: "approved", priority: "medium", requester_user_id: 1, requester_entidade_id: SGA,
      form_data: { host_alvo: 2, porta: "8443" },
      decided_by_user_id: 3, decided_at: "2026-06-17T09:00:00Z",
      created_at: "2026-06-15T09:00:00Z", updated_at: "2026-06-17T09:00:00Z",
    }),
    R({
      id: 13, offering_id: 5, title: "Melhoria: autenticação via SSO no sistema de chamados",
      status: "in_progress", priority: "high", requester_user_id: 8, requester_entidade_id: SGI,
      form_data: { descricao: "Integrar o login do sistema de chamados ao Keycloak corporativo.", data_desejada: "2026-10-01" },
      assignee_user_id: 8, decided_by_user_id: 7, decided_at: "2026-05-06T09:00:00Z",
      created_at: "2026-05-02T09:00:00Z", updated_at: "2026-05-08T10:00:00Z",
    }),
    R({
      id: 14, offering_id: 6, title: "Token de leitura para dashboard de indicadores da SGA",
      status: "approved", priority: "low", requester_user_id: 5, requester_entidade_id: SGA,
      form_data: { nome_integracao: "dashboard-indicadores-sga", escopo: "Leitura" },
      decided_by_user_id: 3, decided_at: "2026-07-03T09:00:00Z",
      created_at: "2026-07-01T09:00:00Z", updated_at: "2026-07-03T09:00:00Z",
    }),
    R({
      id: 15, offering_id: 7, title: "Falha recorrente no backup automático do NTGD",
      status: "delivered", priority: "critical", requester_user_id: 7, requester_entidade_id: NTGD,
      form_data: { descricao_problema: "Job de backup noturno falha desde a última atualização do sistema.", urgencia: "Alta" },
      external_source: "glpi", external_ref: "GLPI-13655", external_url: "https://glpi.pi.gov.br/tickets/13655",
      cached_title: "Falha backup NTGD", cached_status: "Fechado", cached_at: "2026-02-24T17:00:00Z",
      delivered_by_user_id: 8, delivered_at: "2026-02-24T17:00:00Z",
      decided_by_user_id: 8, decided_at: "2026-02-21T09:00:00Z",
      fulfilled_asset_type: "host", fulfilled_asset_id: 4,
      created_at: "2026-02-20T08:00:00Z", updated_at: "2026-02-24T17:00:00Z",
    }),
    R({
      id: 16, offering_id: 8, title: "Banco gerenciado para ambiente de homologação do Portal do Servidor",
      status: "submitted", priority: "medium", requester_user_id: 1, requester_entidade_id: SGA,
      form_data: { plano: "Standard - 2 vCPU / 8GB", armazenamento_gb: 50, nome_banco: "portal_homolog" },
      created_at: "2026-08-26T11:00:00Z", updated_at: "2026-08-26T11:00:00Z",
    }),
    R({
      id: 17, offering_id: 1, title: "VM adicional para o cluster de monitoramento da ETIPI",
      status: "rejected", priority: "medium", requester_user_id: 3, requester_entidade_id: ETIPI,
      form_data: { ambiente: "Produção", vcpu: 4, ram_gb: 16, sistema_operacional: "Rocky Linux 9" },
      decided_by_user_id: 3, decided_at: "2026-03-20T09:00:00Z",
      created_at: "2026-03-18T09:00:00Z", updated_at: "2026-03-20T09:00:00Z",
    }),
    R({
      id: 18, offering_id: 2, title: "Registro CNAME para redirecionamento de chamados.sead",
      status: "needs_info", priority: "low", requester_user_id: 8, requester_entidade_id: SGI,
      form_data: { subdominio: "suporte.sead.pi.gov.br", tipo_registro: "CNAME" },
      created_at: "2026-08-05T09:00:00Z", updated_at: "2026-08-06T10:00:00Z",
    }),
    R({
      id: 19, offering_id: 3, title: "Acesso administrativo temporário para migração de dados",
      status: "cancelled", priority: "medium", requester_user_id: 6, requester_entidade_id: TRIN,
      form_data: { justificativa: "Migração pontual de dados do parceiro Trin para o novo sistema.", acesso_administrativo: true },
      created_at: "2026-04-27T09:00:00Z", updated_at: "2026-04-29T09:00:00Z",
    }),
    R({
      id: 20, offering_id: 4, title: "Vincular serviço de cache Redis ao host de produção",
      status: "delivered", priority: "medium", requester_user_id: 3, requester_entidade_id: ETIPI,
      form_data: { host_alvo: 3, porta: "6379" },
      external_source: "glpi", external_ref: "GLPI-12980", external_url: "https://glpi.pi.gov.br/tickets/12980",
      cached_title: "Vínculo Redis", cached_status: "Fechado", cached_at: "2026-01-30T15:00:00Z",
      delivered_by_user_id: 3, delivered_at: "2026-01-30T15:00:00Z",
      decided_by_user_id: 3, decided_at: "2026-01-29T09:00:00Z",
      fulfilled_asset_type: "service", fulfilled_asset_id: 4,
      created_at: "2026-01-28T09:00:00Z", updated_at: "2026-01-30T15:00:00Z",
    }),
    R({
      id: 21, offering_id: 5, title: "Melhoria: notificações por e-mail no sistema de chamados",
      status: "under_review", priority: "medium", requester_user_id: 2, requester_entidade_id: SGP,
      form_data: { descricao: "Enviar e-mail ao solicitante a cada mudança de status do chamado.", modulos_afetados: ["chamados", "notificacoes"] },
      created_at: "2026-08-15T09:00:00Z", updated_at: "2026-08-16T09:00:00Z",
    }),
    R({
      id: 22, offering_id: 6, title: "Token administrativo para integração com fornecedor Syslae",
      status: "cancelled", priority: "high", requester_user_id: 7, requester_entidade_id: NTGD,
      form_data: { nome_integracao: "syslae-faturamento", escopo: "Administrativo" },
      created_at: "2026-05-30T09:00:00Z", updated_at: "2026-06-01T09:00:00Z",
    }),
    R({
      id: 23, offering_id: 7, title: "Suporte para configuração de HTTPS no ambiente de homologação",
      status: "submitted", priority: "low", requester_user_id: 1, requester_entidade_id: SGA,
      form_data: { descricao_problema: "Certificado TLS do ambiente de homologação expirou.", urgencia: "Média" },
      created_at: "2026-08-27T10:00:00Z", updated_at: "2026-08-27T10:00:00Z",
    }),
    R({
      id: 24, offering_id: 8, title: "Aumento de armazenamento do cluster PostgreSQL de produção",
      status: "under_review", priority: "high", requester_user_id: 3, requester_entidade_id: ETIPI,
      form_data: { plano: "Performance - 4 vCPU / 16GB", armazenamento_gb: 500, nome_banco: "pg-prod-01" },
      created_at: "2026-08-18T09:00:00Z", updated_at: "2026-08-19T09:00:00Z",
    }),
    R({
      id: 25, offering_id: 1, title: "VM para ambiente de desenvolvimento do módulo de Folha de Pagamento",
      status: "approved", priority: "medium", requester_user_id: 7, requester_entidade_id: NTGD,
      form_data: { ambiente: "Desenvolvimento", vcpu: 2, ram_gb: 8, sistema_operacional: "Ubuntu 24.04 LTS" },
      decided_by_user_id: 3, decided_at: "2026-07-12T09:00:00Z",
      created_at: "2026-07-10T09:00:00Z", updated_at: "2026-07-12T09:00:00Z",
    }),
  ];
}

function events(userList: User[]): RequestEvent[] {
  let seq = 1;
  const name = (id: number) => userList.find((u) => u.id === id)?.display_name ?? "";
  const status = (requestId: number, from: string, to: string, userId: number, at: string, body = ""): RequestEvent => ({
    id: seq++, request_id: requestId, user_id: userId, user_name: name(userId), kind: "status", body, from_status: from, to_status: to, created_at: at,
  });
  const comment = (requestId: number, userId: number, body: string, at: string): RequestEvent => ({
    id: seq++, request_id: requestId, user_id: userId, user_name: name(userId), kind: "comment", body, from_status: "", to_status: "", created_at: at,
  });

  const out: RequestEvent[] = [];

  // request 1 (under_review, cross-branch star)
  out.push(status(1, "", "submitted", 5, "2026-08-10T13:20:00Z"));
  out.push(status(1, "submitted", "under_review", 3, "2026-08-11T09:00:00Z"));
  out.push(comment(1, 3, "Precisamos confirmar o ambiente de destino antes de aprovar o provisionamento.", "2026-08-11T09:05:00Z"));
  // request 2 (delivered)
  out.push(status(2, "", "submitted", 1, "2026-02-03T08:30:00Z"));
  out.push(comment(2, 1, "Registro solicitado com urgência para o lançamento da nova versão do Portal.", "2026-02-03T08:35:00Z"));
  out.push(status(2, "submitted", "under_review", 3, "2026-02-04T09:00:00Z"));
  out.push(status(2, "under_review", "approved", 3, "2026-02-04T10:00:00Z"));
  out.push(status(2, "approved", "in_progress", 3, "2026-02-05T10:00:00Z"));
  out.push(status(2, "in_progress", "delivered", 3, "2026-02-06T16:00:00Z"));
  // request 3 (approved)
  out.push(status(3, "", "submitted", 8, "2026-05-11T14:00:00Z"));
  out.push(comment(3, 7, "Justificativa aceita, aguardando liberação do time de segurança.", "2026-05-12T09:00:00Z"));
  out.push(status(3, "submitted", "under_review", 7, "2026-05-13T09:00:00Z"));
  out.push(status(3, "under_review", "approved", 7, "2026-05-13T11:00:00Z"));
  // request 4 (in_progress)
  out.push(status(4, "", "submitted", 3, "2026-06-01T09:10:00Z"));
  out.push(status(4, "submitted", "under_review", 3, "2026-06-02T09:00:00Z"));
  out.push(status(4, "under_review", "approved", 3, "2026-06-03T09:00:00Z"));
  out.push(comment(4, 3, "Serviço de cache validado em ambiente de testes antes do vínculo.", "2026-06-04T09:30:00Z"));
  out.push(status(4, "approved", "in_progress", 3, "2026-06-04T10:00:00Z"));
  // request 5 (submitted)
  out.push(status(5, "", "submitted", 1, "2026-08-20T10:15:00Z"));
  // request 6 (delivered)
  out.push(status(6, "", "submitted", 3, "2026-01-15T08:00:00Z"));
  out.push(status(6, "submitted", "under_review", 3, "2026-01-16T09:00:00Z"));
  out.push(status(6, "under_review", "approved", 3, "2026-01-17T09:00:00Z"));
  out.push(status(6, "approved", "in_progress", 3, "2026-01-18T09:00:00Z"));
  out.push(status(6, "in_progress", "delivered", 3, "2026-01-20T15:00:00Z"));
  out.push(comment(6, 3, "Token de integração emitido e compartilhado com a equipe pelo canal seguro.", "2026-01-20T15:05:00Z"));
  // request 7 (rejected)
  out.push(status(7, "", "submitted", 2, "2026-03-02T08:00:00Z"));
  out.push(status(7, "submitted", "under_review", 8, "2026-03-03T09:00:00Z"));
  out.push(status(7, "under_review", "rejected", 8, "2026-03-04T09:00:00Z", "Instabilidade já tratada pela correção de performance do último release."));
  // request 8 (needs_info)
  out.push(status(8, "", "submitted", 7, "2026-07-22T09:00:00Z"));
  out.push(status(8, "submitted", "under_review", 7, "2026-07-22T10:00:00Z"));
  out.push(comment(8, 7, "Favor detalhar o volume estimado de dados para dimensionar o armazenamento.", "2026-07-23T09:00:00Z"));
  out.push(status(8, "under_review", "needs_info", 7, "2026-07-24T11:00:00Z"));
  // request 9 (cancelled)
  out.push(status(9, "", "submitted", 8, "2026-04-09T10:00:00Z"));
  out.push(status(9, "submitted", "cancelled", 8, "2026-04-10T09:00:00Z"));
  // request 10 (delivered)
  out.push(status(10, "", "submitted", 3, "2026-01-05T09:00:00Z"));
  out.push(status(10, "submitted", "under_review", 3, "2026-01-06T09:00:00Z"));
  out.push(status(10, "under_review", "approved", 3, "2026-01-06T10:00:00Z"));
  out.push(status(10, "approved", "in_progress", 3, "2026-01-07T10:00:00Z"));
  out.push(status(10, "in_progress", "delivered", 3, "2026-01-08T14:00:00Z"));
  // request 11 (submitted)
  out.push(status(11, "", "submitted", 2, "2026-08-24T09:30:00Z"));
  // request 12 (approved)
  out.push(status(12, "", "submitted", 1, "2026-06-15T09:00:00Z"));
  out.push(status(12, "submitted", "under_review", 3, "2026-06-16T09:00:00Z"));
  out.push(status(12, "under_review", "approved", 3, "2026-06-17T09:00:00Z"));
  out.push(comment(12, 3, "Aprovado. Aguardando janela de manutenção para o vínculo do serviço.", "2026-06-17T09:05:00Z"));
  // request 13 (in_progress)
  out.push(status(13, "", "submitted", 8, "2026-05-02T09:00:00Z"));
  out.push(status(13, "submitted", "under_review", 7, "2026-05-04T09:00:00Z"));
  out.push(status(13, "under_review", "approved", 7, "2026-05-06T09:00:00Z"));
  out.push(status(13, "approved", "in_progress", 7, "2026-05-08T10:00:00Z"));
  // request 14 (approved)
  out.push(status(14, "", "submitted", 5, "2026-07-01T09:00:00Z"));
  out.push(status(14, "submitted", "under_review", 3, "2026-07-02T09:00:00Z"));
  out.push(status(14, "under_review", "approved", 3, "2026-07-03T09:00:00Z"));
  // request 15 (delivered)
  out.push(status(15, "", "submitted", 7, "2026-02-20T08:00:00Z"));
  out.push(status(15, "submitted", "under_review", 8, "2026-02-20T14:00:00Z"));
  out.push(status(15, "under_review", "approved", 8, "2026-02-21T09:00:00Z"));
  out.push(status(15, "approved", "in_progress", 8, "2026-02-22T09:00:00Z"));
  out.push(status(15, "in_progress", "delivered", 8, "2026-02-24T17:00:00Z"));
  out.push(comment(15, 8, "Backup restabelecido, monitoramento reforçado por 72 horas.", "2026-02-24T17:10:00Z"));
  // request 16 (submitted)
  out.push(status(16, "", "submitted", 1, "2026-08-26T11:00:00Z"));
  // request 17 (rejected)
  out.push(status(17, "", "submitted", 3, "2026-03-18T09:00:00Z"));
  out.push(status(17, "submitted", "under_review", 3, "2026-03-19T09:00:00Z"));
  out.push(status(17, "under_review", "rejected", 3, "2026-03-20T09:00:00Z", "Cluster de monitoramento já possui capacidade suficiente neste ciclo."));
  // request 18 (needs_info)
  out.push(status(18, "", "submitted", 8, "2026-08-05T09:00:00Z"));
  out.push(status(18, "submitted", "under_review", 8, "2026-08-05T14:00:00Z"));
  out.push(comment(18, 8, "Poderia informar qual subdomínio deve apontar para o CNAME?", "2026-08-06T09:30:00Z"));
  out.push(status(18, "under_review", "needs_info", 8, "2026-08-06T10:00:00Z"));
  // request 19 (cancelled)
  out.push(status(19, "", "submitted", 6, "2026-04-27T09:00:00Z"));
  out.push(status(19, "submitted", "under_review", 7, "2026-04-28T09:00:00Z"));
  out.push(status(19, "under_review", "cancelled", 6, "2026-04-29T09:00:00Z", "Migração adiada para o próximo trimestre."));
  // request 20 (delivered)
  out.push(status(20, "", "submitted", 3, "2026-01-28T09:00:00Z"));
  out.push(status(20, "submitted", "under_review", 3, "2026-01-28T15:00:00Z"));
  out.push(status(20, "under_review", "approved", 3, "2026-01-29T09:00:00Z"));
  out.push(status(20, "approved", "in_progress", 3, "2026-01-29T15:00:00Z"));
  out.push(status(20, "in_progress", "delivered", 3, "2026-01-30T15:00:00Z"));
  // request 21 (under_review)
  out.push(status(21, "", "submitted", 2, "2026-08-15T09:00:00Z"));
  out.push(status(21, "submitted", "under_review", 7, "2026-08-16T09:00:00Z"));
  // request 22 (cancelled)
  out.push(status(22, "", "submitted", 7, "2026-05-30T09:00:00Z"));
  out.push(status(22, "submitted", "cancelled", 7, "2026-06-01T09:00:00Z"));
  // request 23 (submitted)
  out.push(status(23, "", "submitted", 1, "2026-08-27T10:00:00Z"));
  // request 24 (under_review)
  out.push(status(24, "", "submitted", 3, "2026-08-18T09:00:00Z"));
  out.push(comment(24, 3, "Analisando impacto do aumento de armazenamento no cluster de produção.", "2026-08-19T08:30:00Z"));
  out.push(status(24, "submitted", "under_review", 3, "2026-08-19T09:00:00Z"));
  // request 25 (approved)
  out.push(status(25, "", "submitted", 7, "2026-07-10T09:00:00Z"));
  out.push(status(25, "submitted", "under_review", 3, "2026-07-11T09:00:00Z"));
  out.push(status(25, "under_review", "approved", 3, "2026-07-12T09:00:00Z"));

  return out;
}

export function seed(): Seed {
  const entidadeList = entidades();
  const userList = users();
  // Every seeded offering carries a `global` grant, as B1's v85 migration will —
  // without it a fresh install would show an empty catalog to non-admins.
  const offeringList = offerings().map((o) => ({
    ...o,
    entidades: o.entidades ?? { creator_entidade_id: null, responsible_entidade_ids: [], is_global: true },
  }));
  return {
    entidades: entidadeList,
    users: userList,
    actorId: 1,
    enums: enums(),
    hosts: hosts(),
    services: services(),
    dns: dns(),
    projects: projects(),
    apiCatalogs: apiCatalogs(),
    databases: databases(),
    tools: tools(),
    offerings: offeringList,
    requests: requests(offeringList),
    events: events(userList),
    ...shares(),
    issues: issues(),
    proxmoxServers: [
      { id: 1, name: "Cluster SEAD 1", base_url: "https://pve1.sead.pi.gov.br:8006", token_id: "bridge@pve!sync", has_token: true, token: "mock", skip_verify: true, enabled: true, created_at: "2026-09-01T10:00:00Z", updated_at: "2026-09-01T10:00:00Z" },
      { id: 2, name: "Cluster SEAD 2", base_url: "https://pve2.sead.pi.gov.br:8006", token_id: "bridge@pve!sync", has_token: true, token: "mock", skip_verify: true, enabled: false, created_at: "2026-09-02T10:00:00Z", updated_at: "2026-09-02T10:00:00Z" },
    ],
    homePrefs: {},
  };
}

// Project 1's board, as its backlog on a share link reads it (bundle 6): items
// with a markdown specification, one with none, one done — and the two that
// never leave Bridge, an archived one and one created from a monitoring alert.
function issues(): Issue[] {
  const mk = (id: number, status: string, position: number, title: string, description: string, o: Partial<Issue> = {}): Issue => ({
    id, project_id: 1, service_id: null, entity_type: "project", entity_id: 1, title, description, status, priority: "medium",
    assignee: "", source: "manual", source_ref: "", created_by: 1, position,
    created_at: "2026-11-03T09:00:00Z", updated_at: "2026-11-27T14:00:00Z", ...o,
  });
  return [
    mk(101, "in_progress", 0, "Login único com gov.br",
      "## Objetivo\n\nPermitir que o servidor entre no portal com a conta **gov.br**, sem criar outra senha.\n\n## Critérios de aceite\n\n- Botão \"Entrar com gov.br\" na tela de login\n- O primeiro acesso vincula o CPF ao cadastro do servidor\n- Contas de nível bronze veem como subir de nível\n\n> Depende da homologação do cliente OAuth junto ao gov.br.",
      { priority: "critical", expected_end_date: "2026-12-15", assignee_ids: [1, 8] }),
    mk(102, "in_progress", 1, "Consulta de contracheque",
      "Listar os contracheques dos últimos 12 meses e permitir baixar cada um em PDF.\n\n| Campo | Origem |\n|---|---|\n| Competência | folha |\n| Valor líquido | folha |\n",
      { priority: "high", expected_end_date: "2026-12-20", assignee_ids: [7] }),
    mk(103, "review", 0, "Tela de dados cadastrais", "Mostrar nome, matrícula, órgão e lotação. Somente leitura nesta etapa.", { assignee_ids: [1] }),
    mk(104, "todo", 0, "Solicitação de férias",
      "1. O servidor escolhe o período\n2. A chefia imediata aprova\n3. O RH confirma\n\nAs regras de saldo estão em `docs/ferias.md`.",
      { priority: "high", expected_end_date: "2027-01-30" }),
    mk(105, "todo", 1, "Aviso de manutenção programada", ""),
    mk(106, "backlog", 0, "Aplicativo para celular", "Avaliar se o portal responsivo basta antes de abrir um aplicativo.", { priority: "low" }),
    mk(107, "done", 0, "Protótipo navegável", "Protótipo validado com a SGA em outubro.", { end_date: "2026-10-28" }),
    mk(108, "todo", 2, "Migrar o servidor de homologação", "Anotação interna: trocar a senha do banco antes.", { archived: true }),
    mk(109, "todo", 3, "Disco cheio em srv-sga-web01", "Alerta do Sentinel: /var em 96%.", { source: "alert", priority: "critical" }),
  ];
}

// Share bundles for /shares: a recoverable live link with a passphrase, a
// legacy one (no stored token — reveal answers 409), a revoked one, one that
// collects workbooks for project 1 (a template out, one file received), and
// one carrying project 1's backlog.
function shares(): Pick<Seed, "contacts" | "shareBundles" | "shareAccessLog" | "shareFiles" | "shareSubmissions"> {
  const contact = (id: number, name: string, entity: string): Contact => ({
    id, name, phone: "", role: "", entity, notes: "", is_external: true,
  });
  // submission_count / last_submission_at are derived from shareSubmissions on read.
  const base = { description: "", max_views: null, view_count: 0, created_by: 1, created_by_name: "Ana Clara Exemplo", revoked_at: null, deleted_at: null, recipient_label: "",
    accepts_uploads: false, upload_max_files: 0, upload_max_bytes: 0, submission_count: 0 };
  return {
    contacts: [contact(1, "João Exemplo", "PGE"), contact(2, "Lia Exemplo", "Vobys")],
    shareBundles: [
      {
        ...base, id: 1, title: "PGE — Servidores e SEI", created_at: "2026-09-20T10:00:00Z", expires_at: "2026-11-01T00:00:00Z",
        has_passphrase: true, recoverable: true, recipient_contact_id: 1, recipient_name: "João Exemplo", recipient_label: "PGE",
        view_count: 3, last_access_at: "2026-09-28T14:12:00Z",
        items: [
          { type: "api_doc", ref_id: 1, label: "API Servidores" },
          { type: "wiki_doc", ref_id: 0, ref_key: "w-1", label: "Gateway: como obter token" },
          { type: "secret", ref_id: 9, label: "servidores-integracao-pge" },
        ],
        token: "mock-token-pge", passphrase: "pge-2026",
      },
      {
        ...base, id: 2, title: "IAPEP (antigo)", created_at: "2026-03-02T09:00:00Z", expires_at: null,
        has_passphrase: false, recoverable: false, view_count: 41, last_access_at: "2026-09-30T08:00:00Z",
        recipient_label: "IAPEP",
        items: [{ type: "api_doc", ref_id: 1, label: "API Servidores" }],
      },
      {
        ...base, id: 3, title: "Vobys", created_at: "2026-05-10T09:00:00Z", expires_at: "2026-06-10T09:00:00Z",
        has_passphrase: true, recoverable: true, revoked_at: "2026-06-01T09:00:00Z",
        recipient_contact_id: 2, recipient_name: "Lia Exemplo",
        items: [{ type: "wiki_collection", ref_id: 0, ref_key: "c-1", label: "Integrações" }],
        token: "mock-token-vobys", passphrase: "vobys",
      },
      {
        ...base, id: 4, title: "Portal do Servidor — planilhas", created_at: "2026-11-20T10:30:00Z", expires_at: "2027-06-30T00:00:00Z",
        has_passphrase: true, recoverable: true, recipient_contact_id: 1, recipient_name: "João Exemplo", recipient_label: "PGE",
        view_count: 2, last_access_at: "2026-11-28T15:31:00Z",
        accepts_uploads: true, upload_max_files: 10, upload_max_bytes: 5 << 20, project_id: 1,
        items: [{ type: "file", ref_id: 1, label: "modelo-servidores.xlsx" }],
        token: "mock-token-planilhas", passphrase: "planilhas-2026",
      },
      // Someone else's link on the same project: read-only for the acting persona, apart from what it receives.
      {
        ...base, id: 5, title: "Portal do Servidor — planilhas", created_by: 8, created_by_name: "Heitor Exemplo Castro",
        created_at: "2026-11-25T09:00:00Z", expires_at: "2027-06-30T00:00:00Z", has_passphrase: true, recoverable: true, recipient_label: "SEFAZ",
        accepts_uploads: true, upload_max_files: 10, upload_max_bytes: 5 << 20, project_id: 1,
        items: [{ type: "file", ref_id: 1, label: "modelo-servidores.xlsx" }],
        token: "mock-token-sefaz", passphrase: "sefaz-2026",
      },
      // Project 1's backlog, every column, with assignee names. No passphrase: /share/mock-token-backlog opens at once.
      {
        ...base, id: 6, title: "Backlog: Portal do Servidor Estadual", created_at: "2026-11-26T09:00:00Z", expires_at: "2027-06-30T00:00:00Z",
        has_passphrase: false, recoverable: true, recipient_contact_id: 2, recipient_name: "Lia Exemplo", recipient_label: "Vobys",
        items: [{ type: "issues", ref_id: 1, label: "Portal do Servidor Estadual", selector: '{"statuses":["backlog","todo","in_progress","review","done"],"assignees":true}' }],
        token: "mock-token-backlog",
      },
    ],
    shareAccessLog: [
      { bundle_id: 1, accessed_at: "2026-09-28T14:12:00Z", remote_ip: "200.137.1.10", user_agent: "Mozilla/5.0", used_passphrase: true, action: "redeem" },
      { bundle_id: 2, accessed_at: "2026-09-30T08:00:00Z", remote_ip: "10.0.0.5", user_agent: "curl/8.5", used_passphrase: false, action: "redeem" },
      { bundle_id: 4, accessed_at: "2026-11-28T15:29:00Z", remote_ip: "200.137.1.10", user_agent: "Mozilla/5.0", used_passphrase: false, action: "denied", detail: "passphrase" },
      { bundle_id: 4, accessed_at: "2026-11-28T15:31:00Z", remote_ip: "200.137.1.10", user_agent: "Mozilla/5.0", used_passphrase: true, action: "redeem" },
      { bundle_id: 4, accessed_at: "2026-11-28T15:32:00Z", remote_ip: "200.137.1.10", user_agent: "Mozilla/5.0", used_passphrase: true, action: "file_download", detail: "modelo-servidores.xlsx" },
      { bundle_id: 4, accessed_at: "2026-11-28T15:40:00Z", remote_ip: "200.137.1.10", user_agent: "Mozilla/5.0", used_passphrase: true, action: "upload", detail: "servidores-pge-2026-11.xlsx" },
    ],
    shareFiles: [
      { id: 1, project_id: 1, filename: "modelo-servidores.xlsx", size_bytes: 48_213, sha256: "3f1c9a7be2d04c56a8f0b1d2e3c4a5967788990a1b2c3d4e5f60718293a4b5c6",
        content_type: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", created_by_name: "Ana Clara Exemplo", created_at: "2026-11-20T10:00:00Z" },
    ],
    shareSubmissions: [
      { bundle_id: 4, id: 1, filename: "servidores-pge-2026-11.xlsx", size_bytes: 91_402, sha256: "9b2e4d6f8a0c1e3f5a7b9d0c2e4f6a8b0d1f3a5c7e9b0d2f4a6c8e0b1d3f5a7c",
        note: "Dados de novembro", received_at: "2026-11-28T15:40:00Z", remote_ip: "200.137.1.10", status: "received", status_note: "",
        purge_after: "2027-01-27T15:40:00Z", purged: false },
    ],
  };
}
