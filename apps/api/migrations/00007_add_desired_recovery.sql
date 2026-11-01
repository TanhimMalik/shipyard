-- +goose Up
ALTER TABLE runtime_instances
    ADD COLUMN absent_at timestamptz CHECK (absent_at IS NULL OR isfinite(absent_at)),
    ADD COLUMN retire_after timestamptz CHECK (retire_after IS NULL OR isfinite(retire_after));
UPDATE runtime_instances i SET retire_after = now() + interval '5 seconds'
    FROM deployments d WHERE d.id = i.deployment_id AND d.status = 'SUPERSEDED';

ALTER TABLE active_routes
    ADD COLUMN instance_id uuid,
    ADD COLUMN container_id text,
    ADD COLUMN host_port integer;
UPDATE active_routes r SET instance_id = a.instance_id, container_id = a.container_id, host_port = a.host_port
    FROM activation_intents a WHERE a.deployment_id = r.deployment_id;
ALTER TABLE active_routes
    ALTER COLUMN instance_id SET NOT NULL,
    ALTER COLUMN container_id SET NOT NULL,
    ALTER COLUMN host_port SET NOT NULL,
    ADD CONSTRAINT active_routes_container_check CHECK (container_id ~ '^[0-9a-f]{64}$'),
    ADD CONSTRAINT active_routes_port_check CHECK (host_port BETWEEN 1 AND 65535),
    ADD CONSTRAINT active_routes_instance_fkey FOREIGN KEY (instance_id, deployment_id)
        REFERENCES runtime_instances(id, deployment_id) ON DELETE RESTRICT;

ALTER TABLE activation_intents
    ADD COLUMN previous_instance_id uuid,
    ADD COLUMN previous_container_id text,
    ADD COLUMN previous_host_port integer;
UPDATE activation_intents a SET previous_instance_id = p.instance_id,
    previous_container_id = p.container_id, previous_host_port = p.host_port
    FROM activation_intents p WHERE p.deployment_id = a.previous_deployment_id;
ALTER TABLE activation_intents
    ADD CONSTRAINT activation_intents_previous_snapshot_check CHECK (
        (previous_deployment_id IS NULL AND previous_instance_id IS NULL
         AND previous_container_id IS NULL AND previous_host_port IS NULL)
        OR (previous_deployment_id IS NOT NULL AND previous_instance_id IS NOT NULL
            AND previous_container_id IS NOT NULL AND previous_container_id ~ '^[0-9a-f]{64}$'
            AND previous_host_port IS NOT NULL AND previous_host_port BETWEEN 1 AND 65535)
    ),
    ADD CONSTRAINT activation_intents_previous_instance_fkey FOREIGN KEY (previous_instance_id, previous_deployment_id)
        REFERENCES runtime_instances(id, deployment_id) ON DELETE RESTRICT;

CREATE TABLE desired_apps (
    project_id uuid PRIMARY KEY REFERENCES projects(id) ON DELETE RESTRICT,
    deployment_id uuid NOT NULL,
    running boolean NOT NULL,
    instance_count integer NOT NULL,
    generation bigint NOT NULL DEFAULT 1 CHECK (generation > 0),
    retry_after timestamptz CHECK (retry_after IS NULL OR isfinite(retry_after)),
    updated_at timestamptz NOT NULL DEFAULT now() CHECK (isfinite(updated_at)),
    CONSTRAINT desired_apps_deployment_fkey FOREIGN KEY (deployment_id, project_id)
        REFERENCES deployments(id, project_id) ON DELETE RESTRICT,
    CONSTRAINT desired_apps_count_check CHECK ((running AND instance_count = 1) OR (NOT running AND instance_count = 0))
);
INSERT INTO desired_apps (project_id, deployment_id, running, instance_count)
    SELECT project_id, deployment_id, true, 1 FROM active_routes;

CREATE TABLE recovery_attempts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid NOT NULL REFERENCES projects(id) ON DELETE RESTRICT,
    deployment_id uuid NOT NULL,
    generation bigint NOT NULL CHECK (generation > 0),
    instance_id uuid NOT NULL UNIQUE,
    previous_instance_id uuid NOT NULL,
    previous_container_id text NOT NULL CHECK (previous_container_id ~ '^[0-9a-f]{64}$'),
    previous_host_port integer NOT NULL CHECK (previous_host_port BETWEEN 1 AND 65535),
    target_container_id text CHECK (target_container_id ~ '^[0-9a-f]{64}$'),
    target_host_port integer CHECK (target_host_port BETWEEN 1 AND 65535),
    status text NOT NULL CHECK (status IN ('STARTING', 'HEALTH_CHECKING', 'ACTIVATING', 'FAILED', 'COMPLETE')),
    claim_token uuid,
    readiness_passed boolean,
    readiness_attempts integer,
    readiness_status_code integer,
    readiness_checked_at timestamptz,
    failure_reason text,
    created_at timestamptz NOT NULL DEFAULT now() CHECK (isfinite(created_at)),
    updated_at timestamptz NOT NULL DEFAULT now() CHECK (isfinite(updated_at)),
    finished_at timestamptz CHECK (finished_at IS NULL OR isfinite(finished_at)),
    CONSTRAINT recovery_attempts_deployment_fkey FOREIGN KEY (deployment_id, project_id)
        REFERENCES deployments(id, project_id) ON DELETE RESTRICT,
    CONSTRAINT recovery_attempts_instance_fkey FOREIGN KEY (instance_id, deployment_id)
        REFERENCES runtime_instances(id, deployment_id) ON DELETE RESTRICT,
    CONSTRAINT recovery_attempts_previous_fkey FOREIGN KEY (previous_instance_id, deployment_id)
        REFERENCES runtime_instances(id, deployment_id) ON DELETE RESTRICT,
    CONSTRAINT recovery_attempts_distinct_instance_check CHECK (instance_id <> previous_instance_id),
    CONSTRAINT recovery_attempts_target_check CHECK (
        (target_container_id IS NULL AND target_host_port IS NULL AND status <> 'ACTIVATING' AND status <> 'COMPLETE')
        OR (target_container_id IS NOT NULL AND target_host_port IS NOT NULL)
    ),
    CONSTRAINT recovery_attempts_state_check CHECK (
        (status IN ('STARTING', 'HEALTH_CHECKING', 'ACTIVATING') AND claim_token IS NOT NULL
         AND finished_at IS NULL AND failure_reason IS NULL)
        OR (status = 'COMPLETE' AND claim_token IS NULL AND finished_at IS NOT NULL AND failure_reason IS NULL
            AND readiness_passed IS TRUE)
        OR (status = 'FAILED' AND claim_token IS NULL AND finished_at IS NOT NULL
            AND failure_reason IS NOT NULL AND length(failure_reason) BETWEEN 1 AND 1024)
    ),
    CONSTRAINT recovery_attempts_readiness_check CHECK (
        (readiness_passed IS NULL AND readiness_attempts IS NULL AND readiness_status_code IS NULL AND readiness_checked_at IS NULL)
        OR (readiness_passed IS NOT NULL AND readiness_attempts IS NOT NULL AND readiness_attempts > 0
            AND readiness_status_code IS NOT NULL AND (readiness_status_code = 0 OR readiness_status_code BETWEEN 100 AND 999)
            AND readiness_checked_at IS NOT NULL AND isfinite(readiness_checked_at)
            AND (NOT readiness_passed OR readiness_status_code BETWEEN 200 AND 299)
            AND status IN ('HEALTH_CHECKING', 'ACTIVATING', 'FAILED', 'COMPLETE'))
    ),
    CONSTRAINT recovery_attempts_activation_ready_check CHECK (status <> 'ACTIVATING' OR readiness_passed IS TRUE)
);
CREATE UNIQUE INDEX recovery_attempts_one_unfinished ON recovery_attempts (project_id)
    WHERE status IN ('STARTING', 'HEALTH_CHECKING', 'ACTIVATING');
CREATE INDEX recovery_attempts_project_history ON recovery_attempts (project_id, created_at DESC, id DESC);
CREATE INDEX runtime_instances_retirement ON runtime_instances (retire_after, id)
    WHERE retire_after IS NOT NULL AND absent_at IS NULL;

-- +goose Down
LOCK TABLE projects, deployments, runtime_instances, activation_intents, active_routes, desired_apps, recovery_attempts IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM recovery_attempts) OR EXISTS (SELECT 1 FROM desired_apps)
       OR EXISTS (SELECT 1 FROM runtime_instances WHERE absent_at IS NOT NULL OR retire_after IS NOT NULL) THEN
        RAISE EXCEPTION USING ERRCODE = '55000', MESSAGE = 'Cannot remove desired state while managed application data exists.';
    END IF;
    IF EXISTS (SELECT 1 FROM active_routes r JOIN activation_intents a ON a.deployment_id = r.deployment_id
               WHERE ROW(r.instance_id, r.container_id, r.host_port) IS DISTINCT FROM ROW(a.instance_id, a.container_id, a.host_port))
       OR EXISTS (SELECT 1 FROM activation_intents a JOIN activation_intents p ON p.deployment_id = a.previous_deployment_id
                  WHERE ROW(a.previous_instance_id, a.previous_container_id, a.previous_host_port)
                        IS DISTINCT FROM ROW(p.instance_id, p.container_id, p.host_port)) THEN
        RAISE EXCEPTION USING ERRCODE = '55000', MESSAGE = 'Cannot discard recovered route bindings.';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TABLE recovery_attempts;
DROP TABLE desired_apps;
ALTER TABLE activation_intents
    DROP CONSTRAINT activation_intents_previous_instance_fkey,
    DROP CONSTRAINT activation_intents_previous_snapshot_check,
    DROP COLUMN previous_instance_id, DROP COLUMN previous_container_id, DROP COLUMN previous_host_port;
ALTER TABLE active_routes
    DROP CONSTRAINT active_routes_instance_fkey,
    DROP CONSTRAINT active_routes_container_check,
    DROP CONSTRAINT active_routes_port_check,
    DROP COLUMN instance_id, DROP COLUMN container_id, DROP COLUMN host_port;
DROP INDEX runtime_instances_retirement;
ALTER TABLE runtime_instances DROP COLUMN absent_at, DROP COLUMN retire_after;
