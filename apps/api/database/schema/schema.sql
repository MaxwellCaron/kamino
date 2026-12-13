BEGIN;

ALTER DATABASE kamino SET timezone TO 'UTC';

CREATE TYPE inventory_item_kind AS ENUM ('folder', 'vm');
CREATE TYPE principal_type AS ENUM ('user', 'group');
CREATE TYPE principal_provider_type AS ENUM ('proxmox', 'system');
CREATE TYPE reserved_principal_key AS ENUM ('all-users');
CREATE TYPE published_pod_status AS ENUM ('listed', 'unlisted');
CREATE TYPE pod_network_allocation_kind AS ENUM (
    'published_clone',
    'dev_pod',
    'personal_pod',
    'manual_router'
);

-- ----------------------------------------------------------------------------
-- Management permission definitions (reference)
-- ----------------------------------------------------------------------------
-- administrator
-- manager

-- ----------------------------------------------------------------------------
CREATE TABLE principals (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    principal_type      principal_type NOT NULL,
    external_id         TEXT NOT NULL,
    name                TEXT NULL,
    full_name           TEXT NULL,
    description         TEXT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    status              BOOLEAN NULL DEFAULT TRUE,
    retired_at          TIMESTAMPTZ NULL,
    provider_type       principal_provider_type NOT NULL DEFAULT 'proxmox',
    reserved_key        reserved_principal_key UNIQUE,
    CONSTRAINT principals_reserved_group CHECK (reserved_key IS NULL OR
        (principal_type = 'group' AND provider_type = 'system' AND retired_at IS NULL)),
    CONSTRAINT principals_user_full_name_valid
        CHECK (
            full_name IS NULL OR (
                principal_type = 'user'
                AND length(trim(full_name)) > 0
            )
        )
);

CREATE UNIQUE INDEX ux_principals_identity
    ON principals (provider_type, principal_type, external_id) WHERE retired_at IS NULL;

-- ----------------------------------------------------------------------------
-- Browser authentication sessions
-- Stores hashed opaque refresh tokens for rotation and revocation.
-- Access JWTs stay short-lived and are not persisted server-side.
-- ----------------------------------------------------------------------------
CREATE TABLE auth_sessions (
    id                      UUID PRIMARY KEY,
    principal_id            UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    token_hash              TEXT NOT NULL,
    family_id               UUID NOT NULL,
    replaced_by_session_id  UUID NULL REFERENCES auth_sessions(id) ON DELETE SET NULL,
    user_agent              TEXT NULL,
    ip_address              TEXT NULL,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at              TIMESTAMPTZ NOT NULL,
    revoked_at              TIMESTAMPTZ NULL,
    provider_ticket         BYTEA NULL,
    CONSTRAINT auth_sessions_token_hash_not_empty
        CHECK (length(token_hash) > 0)
);

CREATE UNIQUE INDEX ux_auth_sessions_token_hash
    ON auth_sessions (token_hash);

CREATE INDEX ix_auth_sessions_principal_id
    ON auth_sessions (principal_id);

-- Disabling or retiring an identity invalidates existing session families, including
-- after a later re-enable. Retired principals retain their historical references.
CREATE FUNCTION deactivate_principal_access() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    UPDATE auth_sessions SET revoked_at = now(), provider_ticket = NULL
    WHERE principal_id = NEW.id AND revoked_at IS NULL;

    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_deactivate_principal_access
AFTER UPDATE OF status, retired_at ON principals
FOR EACH ROW WHEN (
    (NEW.status IS NOT TRUE AND OLD.status IS DISTINCT FROM NEW.status)
    OR (OLD.retired_at IS NULL AND NEW.retired_at IS NOT NULL)
)
EXECUTE FUNCTION deactivate_principal_access();


CREATE INDEX ix_auth_sessions_family_id
    ON auth_sessions (family_id);

CREATE INDEX ix_auth_sessions_expires_at
    ON auth_sessions (expires_at);

-- Stable handles for Kamino workflows, quotas and historical audit targets.
-- For a guest, pool_path records the placement against which cleanup is verified.
CREATE TABLE resource_references (
    id UUID PRIMARY KEY,
    kind inventory_item_kind NOT NULL,
    name TEXT NOT NULL,
    pool_path TEXT NOT NULL,
    owned BOOLEAN NOT NULL DEFAULT false CHECK (NOT owned OR kind = 'vm' OR pool_path <> ''),
    vm_limit INTEGER CHECK (vm_limit IS NULL OR (vm_limit > 0 AND kind = 'folder'))
);

CREATE UNIQUE INDEX pool_reference_path ON resource_references(pool_path) WHERE kind = 'folder';
CREATE INDEX resource_reference_scope ON resource_references(pool_path);

CREATE TABLE guest_identities (
    inventory_item_id UUID PRIMARY KEY REFERENCES resource_references(id) ON DELETE CASCADE,
    vmid INTEGER NOT NULL UNIQUE CHECK (vmid > 0),
    upstream_uuid UUID NOT NULL,
    node TEXT NOT NULL,
    guest_type TEXT NOT NULL CHECK (guest_type IN ('qemu', 'lxc'))
);

CREATE FUNCTION resource_scope_ids(resource_id UUID)
RETURNS SETOF UUID LANGUAGE sql STABLE AS $$
    SELECT ref.id FROM resource_references ref
    JOIN resource_references root ON root.id = resource_id
    WHERE ref.id = root.id OR (root.kind = 'folder' AND
        (ref.pool_path = root.pool_path OR starts_with(ref.pool_path, root.pool_path || '/')));
$$;

-- ----------------------------------------------------------------------------
-- VM action claims
-- Durable serialization boundary: only one direct mutation may hold a claim
-- on a given inventory item at a time. The unique constraint on
-- inventory_item_id (enforced via the primary key) is what actually blocks
-- concurrent claims; the row lock taken by SELECT ... FOR UPDATE only lasts
-- for the surrounding transaction/statement, so this table is the source of
-- truth for cross-request serialization.
-- ----------------------------------------------------------------------------
CREATE TABLE vm_action_claims (
    inventory_item_id    UUID PRIMARY KEY,
    action               TEXT NOT NULL,
    actor_principal_id   UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    claimed_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    detail               TEXT NULL,
    CONSTRAINT vm_action_claims_action_not_empty
        CHECK (length(trim(action)) > 0)
);

-- ----------------------------------------------------------------------------
-- Folder VM capacity reservations
-- Serialization boundary for folder VM capacity checks.
-- ----------------------------------------------------------------------------
CREATE TABLE folder_vm_capacity_reservations (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    folder_id   UUID NOT NULL REFERENCES resource_references(id) ON DELETE CASCADE,
    vm_count    INTEGER NOT NULL CHECK (vm_count > 0),
    operation   TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT folder_vm_capacity_reservations_operation_not_empty
        CHECK (length(trim(operation)) > 0)
);

-- ----------------------------------------------------------------------------
-- Management permission grants
-- Applies to non-inventory management surfaces and only to group principals.
-- ----------------------------------------------------------------------------
CREATE TABLE management_permission_grants (
    group_principal_id UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    permission_key     TEXT NOT NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (group_principal_id, permission_key),
    CONSTRAINT management_permission_grants_permission_key_not_empty
        CHECK (length(trim(permission_key)) > 0)
);

CREATE INDEX ix_management_permission_grants_permission_key
    ON management_permission_grants (permission_key);

CREATE TABLE pod_clone_targets (
    key                          TEXT PRIMARY KEY,
    label                        TEXT NOT NULL,
    network_profile_key          TEXT NOT NULL,
    lan_vnet                     TEXT NOT NULL,
    dmz_vnet                     TEXT NULL,
    wan_bridge                   TEXT NOT NULL,
    wan_subnet                   TEXT NOT NULL,
    network_min                  INTEGER NOT NULL CHECK (network_min BETWEEN 1 AND 254),
    network_max                  INTEGER NOT NULL CHECK (network_max BETWEEN 1 AND 254),
    cloud_init_storage           TEXT NOT NULL,
    is_default                   BOOLEAN NOT NULL DEFAULT false,
    is_personal                  BOOLEAN NOT NULL DEFAULT false,
    created_at                   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at                   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT pod_clone_targets_key_format
        CHECK (key ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND length(key) <= 32),
    CONSTRAINT pod_clone_targets_label_valid
        CHECK (length(trim(label)) > 0 AND length(label) <= 48),
    CONSTRAINT pod_clone_targets_lan_vnet_format
        CHECK (lan_vnet ~ '^[A-Za-z][A-Za-z0-9]*$' AND length(lan_vnet) BETWEEN 2 AND 8),
    CONSTRAINT pod_clone_targets_dmz_vnet_format
        CHECK (dmz_vnet IS NULL OR (dmz_vnet ~ '^[A-Za-z][A-Za-z0-9]*$' AND length(dmz_vnet) BETWEEN 2 AND 8)),
    CONSTRAINT pod_clone_targets_vnets_distinct
        CHECK (dmz_vnet IS NULL OR lan_vnet <> dmz_vnet),
    CONSTRAINT pod_clone_targets_network_range
        CHECK (network_min <= network_max),
    CONSTRAINT pod_clone_targets_profile_key_valid
        CHECK (network_profile_key IN ('lan-router-v1', 'lan-dmz-router-v1')),
    CONSTRAINT pod_clone_targets_dmz_matches_profile
        CHECK ((network_profile_key = 'lan-dmz-router-v1') = (dmz_vnet IS NOT NULL)),
    CONSTRAINT pod_clone_targets_wan_bridge_not_empty
        CHECK (length(trim(wan_bridge)) > 0),
    CONSTRAINT pod_clone_targets_wan_subnet_format
        CHECK (wan_subnet ~ '^([0-9]{1,3}\.){2}0\.0/16$'),
    CONSTRAINT pod_clone_targets_cloud_init_storage_not_empty
        CHECK (length(trim(cloud_init_storage)) > 0)
);

CREATE UNIQUE INDEX ux_pod_clone_targets_default
    ON pod_clone_targets (is_default)
    WHERE is_default;

-- Personal pods all land on one designated target.
CREATE UNIQUE INDEX ux_pod_clone_targets_personal
    ON pod_clone_targets (is_personal)
    WHERE is_personal;

CREATE TABLE published_pods (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title                   TEXT NOT NULL,
    slug                    TEXT NOT NULL,
    description             TEXT NOT NULL,
    image_url               TEXT NOT NULL,
    status                  published_pod_status NOT NULL DEFAULT 'listed',
    source_folder_id        UUID NOT NULL REFERENCES resource_references(id) ON DELETE RESTRICT,
    publisher_principal_id  UUID NOT NULL REFERENCES principals(id) ON DELETE RESTRICT,
    network_profile_key     TEXT NOT NULL,
    clone_target_key        TEXT NOT NULL
                            REFERENCES pod_clone_targets(key) ON UPDATE CASCADE ON DELETE RESTRICT,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT published_pods_title_not_empty
        CHECK (length(trim(title)) > 0 AND length(title) <= 32),
    CONSTRAINT published_pods_description_not_empty
        CHECK (length(trim(description)) > 0 AND length(description) <= 128),
    CONSTRAINT published_pods_image_url_not_empty
        CHECK (length(trim(image_url)) > 0),
    CONSTRAINT published_pods_slug_format
        CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    CONSTRAINT published_pods_network_profile_key_not_empty
        CHECK (length(trim(network_profile_key)) > 0)
);

CREATE UNIQUE INDEX ux_published_pods_slug
    ON published_pods (slug);

CREATE INDEX ix_published_pods_status_created_at
    ON published_pods (status, created_at DESC);

CREATE INDEX ix_published_pods_source_folder_id
    ON published_pods (source_folder_id);

CREATE TABLE pod_clone_claims (
    pod_id               UUID NOT NULL REFERENCES published_pods(id) ON DELETE CASCADE,
    user_principal_id    UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    related_owner_ids    UUID[] NOT NULL,
    action               TEXT NOT NULL,
    actor_principal_id   UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    claimed_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (pod_id, user_principal_id),
    CONSTRAINT pod_clone_claims_action_not_empty
        CHECK (length(trim(action)) > 0)
);

CREATE TABLE published_pod_principals (
    pod_id       UUID NOT NULL REFERENCES published_pods(id) ON DELETE CASCADE,
    relation     TEXT NOT NULL CHECK (relation IN ('creator', 'audience')),
    principal_id UUID NOT NULL REFERENCES principals(id) ON DELETE RESTRICT,
    sort_order   INTEGER NOT NULL CHECK (sort_order >= 0),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (pod_id, relation, principal_id),
    UNIQUE (pod_id, relation, sort_order)
);

CREATE INDEX ix_published_pod_principals_principal ON published_pod_principals(principal_id);

CREATE TABLE published_pod_vms (
    id                        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    pod_id                    UUID NOT NULL REFERENCES published_pods(id) ON DELETE CASCADE,
    source_inventory_item_id  UUID NOT NULL REFERENCES resource_references(id) ON DELETE RESTRICT,
    name                      TEXT NOT NULL,
    role_id                   TEXT NOT NULL DEFAULT '',
    is_router                 BOOLEAN NOT NULL DEFAULT false,
    segment_key               TEXT NULL,
    host_octet                INTEGER NULL,
    sort_order                INTEGER NOT NULL CHECK (sort_order >= 0),
    created_at                TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT published_pod_vms_name_not_empty
        CHECK (length(trim(name)) > 0),
    CONSTRAINT published_pod_vms_segment_identity
        CHECK (
            (is_router AND segment_key IS NULL)
            OR (NOT is_router AND segment_key IS NOT NULL AND length(trim(segment_key)) > 0)
        ),
    CONSTRAINT published_pod_vms_host_octet_valid
        CHECK (
            host_octet IS NULL
            OR (NOT is_router AND host_octet BETWEEN 2 AND 254)
        ),
    CONSTRAINT published_pod_vms_host_octet_per_segment
        UNIQUE (pod_id, segment_key, host_octet)
        DEFERRABLE INITIALLY DEFERRED
);

CREATE UNIQUE INDEX ux_published_pod_vms_source
    ON published_pod_vms (pod_id, source_inventory_item_id);

CREATE UNIQUE INDEX ux_published_pod_vms_order
    ON published_pod_vms (pod_id, sort_order);

CREATE TABLE published_pod_tasks (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    pod_id      UUID NOT NULL REFERENCES published_pods(id) ON DELETE CASCADE,
    title       TEXT NOT NULL,
    content     TEXT NOT NULL,
    sort_order  INTEGER NOT NULL CHECK (sort_order >= 0),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT published_pod_tasks_title_not_empty
        CHECK (length(trim(title)) > 0 AND length(title) <= 64),
    CONSTRAINT published_pod_tasks_content_not_empty
        CHECK (length(trim(content)) > 0 AND length(content) <= 4096)
);

CREATE UNIQUE INDEX ux_published_pod_tasks_order
    ON published_pod_tasks (pod_id, sort_order);

CREATE TABLE published_pod_task_questions (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id         UUID NOT NULL REFERENCES published_pod_tasks(id) ON DELETE CASCADE,
    title           TEXT NOT NULL,
    answer_outline  TEXT NOT NULL,
    description     TEXT NULL,
    hint            TEXT NULL,
    sort_order      INTEGER NOT NULL CHECK (sort_order >= 0),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT published_pod_task_questions_title_not_empty
        CHECK (length(trim(title)) > 0 AND length(title) <= 256),
    CONSTRAINT published_pod_task_questions_answer_not_empty
        CHECK (length(trim(answer_outline)) > 0 AND length(answer_outline) <= 256),
    CONSTRAINT published_pod_task_questions_hint_length
        CHECK (hint IS NULL OR length(hint) <= 256)
);

CREATE UNIQUE INDEX ux_published_pod_task_questions_order
    ON published_pod_task_questions (task_id, sort_order);

CREATE TABLE cloned_pods (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    pod_id              UUID NOT NULL REFERENCES published_pods(id) ON DELETE RESTRICT,
    user_principal_id   UUID NOT NULL REFERENCES principals(id) ON DELETE RESTRICT,
    folder_id           UUID NOT NULL REFERENCES resource_references(id) ON DELETE CASCADE,
    network_number      INTEGER NOT NULL CHECK (network_number BETWEEN 1 AND 254),
    network_profile_key TEXT NOT NULL,
    clone_target_key    TEXT NOT NULL
                        REFERENCES pod_clone_targets(key) ON UPDATE CASCADE ON DELETE RESTRICT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (pod_id, user_principal_id),
    UNIQUE (folder_id),
    CONSTRAINT cloned_pods_network_profile_key_not_empty
        CHECK (length(trim(network_profile_key)) > 0)
);

CREATE INDEX ix_cloned_pods_user_created_at
    ON cloned_pods (user_principal_id, created_at DESC);

CREATE INDEX ix_cloned_pods_pod_created_at
    ON cloned_pods (pod_id, created_at DESC);

CREATE TABLE pod_dev_vm_network_assignments (
    inventory_item_id UUID PRIMARY KEY REFERENCES resource_references(id) ON DELETE CASCADE,
    pod_folder_id     UUID NOT NULL REFERENCES resource_references(id) ON DELETE CASCADE,
    is_router         BOOLEAN NOT NULL DEFAULT false,
    segment_key       TEXT NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT pod_dev_vm_network_assignments_segment_identity
        CHECK (
            (is_router AND segment_key IS NULL)
            OR (NOT is_router AND segment_key IS NOT NULL AND length(trim(segment_key)) > 0)
        )
);

CREATE UNIQUE INDEX ux_pod_dev_vm_network_assignments_router
    ON pod_dev_vm_network_assignments (pod_folder_id)
    WHERE is_router;

CREATE TABLE pod_network_allocations (
    id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    network_number        INTEGER NOT NULL CHECK (network_number BETWEEN 1 AND 254),
    kind                  pod_network_allocation_kind NOT NULL,
    network_profile_key   TEXT NULL,
    clone_target_key      TEXT NOT NULL
                          REFERENCES pod_clone_targets(key) ON UPDATE CASCADE ON DELETE RESTRICT,
    allocation_batch_id    UUID NULL,
    allocation_batch_start INTEGER NULL CHECK (allocation_batch_start BETWEEN 1 AND 254),
    folder_id             UUID NOT NULL REFERENCES resource_references(id) ON DELETE CASCADE,
    inventory_item_id     UUID NULL REFERENCES resource_references(id) ON DELETE CASCADE,
    cloned_pod_id         UUID NULL UNIQUE REFERENCES cloned_pods(id) ON DELETE CASCADE,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    personal_owner_id     UUID UNIQUE REFERENCES principals(id) ON DELETE RESTRICT,
    personal_router_id    UUID REFERENCES resource_references(id) ON DELETE SET NULL,
    CONSTRAINT published_clone_allocation_owner CHECK ((kind = 'published_clone') = (cloned_pod_id IS NOT NULL)),
    CONSTRAINT personal_allocation_owner CHECK ((kind = 'personal_pod') = (personal_owner_id IS NOT NULL)),
    CONSTRAINT pod_network_allocations_target_network_key
        UNIQUE (clone_target_key, network_number),
    CONSTRAINT pod_network_allocations_profile_key_not_empty
        CHECK (network_profile_key IS NULL OR length(trim(network_profile_key)) > 0),
    CONSTRAINT pod_network_allocations_batch_start_requires_id
        CHECK (allocation_batch_start IS NULL OR allocation_batch_id IS NOT NULL)
);

CREATE UNIQUE INDEX ux_personal_allocation_folder ON pod_network_allocations(folder_id)
    WHERE kind = 'personal_pod';

CREATE INDEX ix_pod_network_allocations_batch
    ON pod_network_allocations (allocation_batch_id)
    WHERE allocation_batch_id IS NOT NULL;

CREATE UNIQUE INDEX ux_pod_network_allocations_dev_pod_folder
    ON pod_network_allocations (folder_id)
    WHERE kind = 'dev_pod';

-- Targets share numbers only when their tagged VNets and WAN address spaces are isolated.
-- Allocation queries use this view under AcquirePodNetworkAllocationLock.
CREATE VIEW pod_network_unavailable_numbers AS
SELECT target.key AS clone_target_key, allocation.network_number
FROM pod_clone_targets target
JOIN pod_clone_targets allocated_target ON (
    target.lan_vnet = allocated_target.lan_vnet
    OR target.lan_vnet = allocated_target.dmz_vnet
    OR target.dmz_vnet = allocated_target.lan_vnet
    OR target.dmz_vnet = allocated_target.dmz_vnet
    OR (
        target.wan_bridge = allocated_target.wan_bridge
        AND target.wan_subnet = allocated_target.wan_subnet
    )
)
JOIN pod_network_allocations allocation
  ON allocation.clone_target_key = allocated_target.key;

CREATE TABLE cloned_pod_vms (
    cloned_pod_id       UUID NOT NULL REFERENCES cloned_pods(id) ON DELETE CASCADE,
    published_pod_vm_id UUID NOT NULL REFERENCES published_pod_vms(id) ON DELETE RESTRICT,
    inventory_item_id   UUID REFERENCES resource_references(id) ON DELETE SET NULL,
    host_octet          INTEGER NULL,
    sort_order          INTEGER NOT NULL CHECK (sort_order >= 0),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (cloned_pod_id, published_pod_vm_id),
    UNIQUE (inventory_item_id),
    UNIQUE (cloned_pod_id, sort_order),
    CONSTRAINT cloned_pod_vms_host_octet_valid
        CHECK (host_octet IS NULL OR host_octet BETWEEN 2 AND 254)
);

-- Question progress is principal-scoped and independent of any clone.
CREATE TABLE principal_pod_question_answers (
    principal_id        UUID NOT NULL REFERENCES principals(id) ON DELETE RESTRICT,
    source_pod_id       UUID NOT NULL,
    source_task_id      UUID NOT NULL,
    source_question_id  UUID NOT NULL,
    last_cloned_pod_id  UUID NULL,
    pod_slug            TEXT NOT NULL,
    pod_title           TEXT NOT NULL,
    task_title          TEXT NOT NULL,
    question_title      TEXT NOT NULL,
    answer              TEXT NOT NULL,
    is_correct          BOOLEAN NOT NULL DEFAULT false,
    answered_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (principal_id, source_pod_id, source_question_id),
    CONSTRAINT principal_pod_question_answers_answer_not_empty
        CHECK (length(trim(answer)) > 0 AND length(answer) <= 256),
    CONSTRAINT principal_pod_question_answers_labels_not_empty
        CHECK (
            length(trim(pod_slug)) > 0
            AND length(trim(pod_title)) > 0
            AND length(trim(task_title)) > 0
            AND length(trim(question_title)) > 0
        )
);

CREATE INDEX ix_principal_pod_question_answers_activity
    ON principal_pod_question_answers (principal_id, answered_at DESC)
    WHERE is_correct;

CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_principals_set_updated_at
BEFORE UPDATE ON principals
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER trg_pod_clone_targets_set_updated_at
BEFORE UPDATE ON pod_clone_targets
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER trg_published_pods_set_updated_at
BEFORE UPDATE ON published_pods
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER trg_cloned_pods_set_updated_at
BEFORE UPDATE ON cloned_pods
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER trg_pod_network_allocations_set_updated_at
BEFORE UPDATE ON pod_network_allocations
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER trg_principal_pod_question_answers_set_updated_at
BEFORE UPDATE ON principal_pod_question_answers
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

CREATE OR REPLACE FUNCTION published_pods_validate_source_folder()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    item_kind inventory_item_kind;
BEGIN
    SELECT kind
      INTO item_kind
      FROM resource_references
     WHERE id = NEW.source_folder_id;

    IF NOT FOUND THEN
        RAISE EXCEPTION 'Published Pod Folder does not exist';
    END IF;

    IF item_kind <> 'folder' THEN
        RAISE EXCEPTION 'Published pod source must be a folder';
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_published_pods_validate_source_folder
BEFORE INSERT OR UPDATE OF source_folder_id
ON published_pods
FOR EACH ROW
EXECUTE FUNCTION published_pods_validate_source_folder();

CREATE OR REPLACE FUNCTION published_pod_vms_validate_source_vm()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    item_kind inventory_item_kind;
BEGIN
    SELECT kind
      INTO item_kind
      FROM resource_references
     WHERE id = NEW.source_inventory_item_id;

    IF NOT FOUND THEN
        RAISE EXCEPTION 'Published pod VM source does not exist';
    END IF;

    IF item_kind <> 'vm' THEN
        RAISE EXCEPTION 'Published pod VM source must be a VM';
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_published_pod_vms_validate_source_vm
BEFORE INSERT OR UPDATE OF source_inventory_item_id
ON published_pod_vms
FOR EACH ROW
EXECUTE FUNCTION published_pod_vms_validate_source_vm();

CREATE OR REPLACE FUNCTION management_permission_grants_validate_group()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    target_type principal_type;
BEGIN
    SELECT principal_type
      INTO target_type
      FROM principals
     WHERE id = NEW.group_principal_id;

    IF NOT FOUND THEN
        RAISE EXCEPTION 'Management permission grant principal does not exist';
    END IF;

    IF target_type <> 'group' THEN
        RAISE EXCEPTION 'Management permission grants may only target group principals';
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_management_permission_grants_validate_group
BEFORE INSERT OR UPDATE OF group_principal_id
ON management_permission_grants
FOR EACH ROW
EXECUTE FUNCTION management_permission_grants_validate_group();

-- ----------------------------------------------------------------------------
-- Restrict management permission grants to the supported application catalog
-- ----------------------------------------------------------------------------
CREATE OR REPLACE FUNCTION management_permission_grants_validate_key()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.permission_key NOT IN ('administrator', 'manager') THEN
        RAISE EXCEPTION 'Unsupported management permission key: %', NEW.permission_key;
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_management_permission_grants_validate_key
BEFORE INSERT OR UPDATE OF permission_key
ON management_permission_grants
FOR EACH ROW
EXECUTE FUNCTION management_permission_grants_validate_key();

-- ----------------------------------------------------------------------------
CREATE OR REPLACE FUNCTION get_inventory_item_path(p_inventory_item_id UUID)
RETURNS TEXT LANGUAGE sql STABLE AS $$
    SELECT concat_ws('/', 'Proxmox', nullif(pool_path, ''), CASE WHEN kind = 'vm' THEN name END)
    FROM resource_references WHERE id = p_inventory_item_id;
$$;

-- Direct action audit ledger
-- Append-only log of VM and pod actions.
-- Actor and inventory IDs are historical references, not foreign keys: FK
-- ON DELETE actions would mutate append-only rows when targets are deleted.
-- ----------------------------------------------------------------------------
CREATE TABLE action_events (
    id                  BIGSERIAL PRIMARY KEY,
    actor_principal_id  UUID NULL,
    action_kind         TEXT NOT NULL,
    target_kind         TEXT NOT NULL,
    inventory_item_id   UUID NULL,
    pod_id              UUID NULL,
    status              TEXT NOT NULL,
    error_message       TEXT NULL,
    metadata            JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT action_events_action_kind_not_empty
        CHECK (length(trim(action_kind)) > 0),
    CONSTRAINT action_events_target_kind_not_empty
        CHECK (length(trim(target_kind)) > 0),
    CONSTRAINT action_events_status_valid
        CHECK (status IN ('started', 'succeeded', 'failed'))
);

CREATE INDEX ix_action_events_created_at
    ON action_events (created_at DESC, id DESC);

CREATE INDEX ix_action_events_actor_created_at
    ON action_events (actor_principal_id, created_at DESC, id DESC)
    WHERE actor_principal_id IS NOT NULL;

CREATE INDEX ix_action_events_inventory_item_created_at
    ON action_events (inventory_item_id, created_at DESC, id DESC)
    WHERE inventory_item_id IS NOT NULL;

CREATE OR REPLACE FUNCTION action_events_prevent_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'DELETE' AND OLD.created_at < now() - INTERVAL '30 days' THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION 'Action events are append-only';
END;
$$;

CREATE TRIGGER trg_action_events_prevent_update
BEFORE UPDATE OR DELETE ON action_events
FOR EACH ROW
EXECUTE FUNCTION action_events_prevent_mutation();

-- ----------------------------------------------------------------------------
-- Deleted audit target tombstones
-- One row per deleted audit target UUID. Live rows win while they exist; after
-- deletion, audit queries fall back to this final deletion-time snapshot.
-- VM snapshot keys: name, parent_id, parent_name, path, node, vmid.
-- Folder snapshot keys: name, parent_id, parent_name, path.
-- Published Pod snapshot keys: title, slug, folder_path.
-- Pod clone snapshot keys: folder_path.
-- ----------------------------------------------------------------------------
CREATE TABLE action_target_tombstones (
    target_kind  TEXT NOT NULL CHECK (target_kind IN ('vm', 'folder', 'pod', 'pod_clone')),
    target_id    UUID NOT NULL,
    snapshot     JSONB NOT NULL,
    deleted_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (target_kind, target_id)
);

CREATE OR REPLACE FUNCTION snapshot_resource_deletion() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO action_target_tombstones(target_kind, target_id, snapshot)
    SELECT OLD.kind::text, OLD.id, jsonb_strip_nulls(jsonb_build_object(
        'name', OLD.name, 'path', get_inventory_item_path(OLD.id),
        'parent_id', parent.id, 'parent_name', parent.name, 'node', g.node, 'vmid', g.vmid))
    FROM resource_references r
    LEFT JOIN guest_identities g ON g.inventory_item_id = r.id
    LEFT JOIN resource_references parent ON parent.kind = 'folder' AND parent.id <> r.id
        AND parent.pool_path = CASE WHEN r.kind = 'vm' THEN r.pool_path
            ELSE regexp_replace(r.pool_path, '(^|/)[^/]+$', '') END
    WHERE r.id = OLD.id
    ON CONFLICT (target_kind, target_id) DO UPDATE SET
        snapshot = EXCLUDED.snapshot, deleted_at = now();

    IF OLD.kind = 'folder' THEN
        INSERT INTO action_target_tombstones(target_kind, target_id, snapshot)
        SELECT 'pod_clone', id, jsonb_build_object('folder_path', get_inventory_item_path(OLD.id))
        FROM cloned_pods WHERE folder_id = OLD.id
        ON CONFLICT (target_kind, target_id) DO NOTHING;
    END IF;
    RETURN OLD;
END;
$$;
CREATE TRIGGER snapshot_resource_deletion BEFORE DELETE ON resource_references
FOR EACH ROW EXECUTE FUNCTION snapshot_resource_deletion();

CREATE OR REPLACE FUNCTION action_target_tombstones_snapshot_published_pod_delete()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    INSERT INTO action_target_tombstones (target_kind, target_id, snapshot)
    VALUES (
        'pod',
        OLD.id,
        jsonb_strip_nulls(
            jsonb_build_object(
                'title', OLD.title,
                'slug', OLD.slug,
                'folder_path', get_inventory_item_path(OLD.source_folder_id)
            )
        )
    )
    ON CONFLICT (target_kind, target_id) DO NOTHING;

    RETURN OLD;
END;
$$;

CREATE TRIGGER trg_action_target_tombstones_snapshot_published_pod_delete
BEFORE DELETE ON published_pods
FOR EACH ROW
EXECUTE FUNCTION action_target_tombstones_snapshot_published_pod_delete();

CREATE OR REPLACE FUNCTION action_target_tombstones_snapshot_cloned_pod_delete()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    INSERT INTO action_target_tombstones (target_kind, target_id, snapshot)
    VALUES (
        'pod_clone',
        OLD.id,
        jsonb_strip_nulls(
            jsonb_build_object(
                'folder_path', get_inventory_item_path(OLD.folder_id)
            )
        )
    )
    ON CONFLICT (target_kind, target_id) DO NOTHING;

    RETURN OLD;
END;
$$;

CREATE TRIGGER trg_action_target_tombstones_snapshot_cloned_pod_delete
BEFORE DELETE ON cloned_pods
FOR EACH ROW
EXECUTE FUNCTION action_target_tombstones_snapshot_cloned_pod_delete();

-- ----------------------------------------------------------------------------
-- Seed reserved system principals
-- ----------------------------------------------------------------------------
INSERT INTO principals (principal_type, provider_type, external_id, reserved_key, name, description)
VALUES ('group', 'system', 'system:all-users', 'all-users', 'All Users',
        'Reserved system group automatically applied to every authenticated user.');

-- Retain unfinished pod workflows even if their folder or inventory reference disappears.
CREATE TABLE pod_operations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kind TEXT NOT NULL,
    scope TEXT NOT NULL UNIQUE,
    target_pool TEXT NOT NULL DEFAULT '',
    folder_id UUID NULL,
    needs_review BOOLEAN NOT NULL DEFAULT false,
    started_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE pod_operation_vms (
    operation_id UUID NOT NULL REFERENCES pod_operations(id) ON DELETE CASCADE,
    expected_uuid UUID NOT NULL,
    source_item_id UUID NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('clone', 'delete')),
    guest_type TEXT NOT NULL,
    node TEXT NOT NULL,
    vmid INTEGER NOT NULL,
    name TEXT NOT NULL,
    task_kind TEXT NOT NULL DEFAULT '',
    task_node TEXT NOT NULL DEFAULT '',
    task_upid TEXT NOT NULL DEFAULT '',
    inventory_item_id UUID NULL,
    observation TEXT NOT NULL DEFAULT 'Awaiting provider confirmation',
    PRIMARY KEY (operation_id, vmid)
);
CREATE INDEX ix_pod_operation_vms_vmid ON pod_operation_vms (vmid);

COMMIT;
