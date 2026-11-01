-- +goose Up
CREATE TABLE deployment_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    deployment_id uuid NOT NULL REFERENCES deployments(id) ON DELETE RESTRICT,
    kind text NOT NULL CHECK (kind ~ '^[A-Z][A-Z0-9_]{0,63}$'),
    message text NOT NULL CHECK (length(message) BETWEEN 1 AND 1024),
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(metadata) = 'object' AND octet_length(metadata::text) <= 4096),
    created_at timestamptz NOT NULL DEFAULT now() CHECK (isfinite(created_at))
);
CREATE INDEX deployment_events_cursor ON deployment_events (deployment_id, id);

-- Serialize event allocation through the deployment row so a later cursor
-- cannot commit ahead of an earlier event for that same deployment.
-- +goose StatementBegin
CREATE FUNCTION append_deployment_event(target uuid, event_kind text, public_message text, event_metadata jsonb DEFAULT '{}'::jsonb)
RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    PERFORM id FROM deployments WHERE id = target FOR UPDATE;
    INSERT INTO deployment_events (deployment_id, kind, message, metadata)
        VALUES (target, event_kind, public_message, event_metadata);
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION record_deployment_events() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM append_deployment_event(NEW.id, 'DEPLOYMENT_CREATED', 'Deployment queued.');
        RETURN NEW;
    END IF;
    IF OLD.commit_sha IS NULL AND NEW.commit_sha IS NOT NULL THEN
        PERFORM append_deployment_event(NEW.id, 'SOURCE_FETCH_COMPLETED', 'Source checkout completed.',
            jsonb_build_object('commit_sha', NEW.commit_sha));
    END IF;
    IF OLD.readiness_passed IS NULL AND NEW.readiness_passed IS NOT NULL THEN
        PERFORM append_deployment_event(NEW.id,
            CASE WHEN NEW.readiness_passed THEN 'HEALTH_CHECK_PASSED' ELSE 'HEALTH_CHECK_FAILED' END,
            CASE WHEN NEW.readiness_passed THEN 'Application readiness passed.' ELSE 'Application readiness failed.' END,
            jsonb_build_object('attempts', NEW.readiness_attempts, 'status_code', NEW.readiness_status_code,
                'checked_at', NEW.readiness_checked_at));
    END IF;
    IF OLD.status IS NOT DISTINCT FROM NEW.status THEN RETURN NEW; END IF;
    CASE NEW.status
        WHEN 'FETCHING_SOURCE' THEN
            PERFORM append_deployment_event(NEW.id, 'SOURCE_FETCH_STARTED', 'Fetching the configured source.');
        WHEN 'BUILDING' THEN
            PERFORM append_deployment_event(NEW.id, 'BUILD_STARTED', 'Building the container image.');
        WHEN 'STARTING' THEN
            PERFORM append_deployment_event(NEW.id, 'BUILD_COMPLETED', 'Container image built.',
                jsonb_build_object('image_id', NEW.image_id));
            PERFORM append_deployment_event(NEW.id, 'INSTANCE_STARTING', 'Starting the application container.',
                jsonb_build_object('instance_id', NEW.instance_id));
        WHEN 'HEALTH_CHECKING' THEN
            PERFORM append_deployment_event(NEW.id, 'INSTANCE_STARTED', 'Application container started.',
                jsonb_build_object('instance_id', NEW.instance_id));
            PERFORM append_deployment_event(NEW.id, 'HEALTH_CHECK_STARTED', 'Checking application readiness.');
        WHEN 'ACTIVATING' THEN
            PERFORM append_deployment_event(NEW.id, 'ACTIVATION_STARTED', 'Activating the verified application route.');
        WHEN 'RUNNING' THEN
            PERFORM append_deployment_event(NEW.id, 'ROUTE_ACTIVATED', 'Application route activated.',
                jsonb_build_object('instance_id', NEW.instance_id));
        WHEN 'SUPERSEDED' THEN
            PERFORM append_deployment_event(NEW.id, 'DEPLOYMENT_SUPERSEDED', 'A newer deployment became active.');
        WHEN 'FAILED' THEN
            PERFORM append_deployment_event(NEW.id, 'DEPLOYMENT_FAILED', NEW.failure_reason,
                jsonb_build_object('failure_stage', NEW.failure_stage));
        ELSE NULL;
    END CASE;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER deployments_record_events AFTER INSERT OR UPDATE ON deployments
    FOR EACH ROW EXECUTE FUNCTION record_deployment_events();

-- +goose StatementBegin
CREATE FUNCTION record_recovery_events() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM append_deployment_event(NEW.deployment_id, 'INSTANCE_RECOVERY_STARTED', 'Recovering the desired application instance.',
            jsonb_build_object('recovery_id', NEW.id, 'instance_id', NEW.instance_id));
    ELSIF OLD.status IS DISTINCT FROM NEW.status AND NEW.status = 'COMPLETE' THEN
        PERFORM append_deployment_event(NEW.deployment_id, 'INSTANCE_RECOVERED', 'Desired application instance recovered and routed.',
            jsonb_build_object('recovery_id', NEW.id, 'instance_id', NEW.instance_id,
                'container_id', NEW.target_container_id, 'host_port', NEW.target_host_port));
    ELSIF OLD.status IS DISTINCT FROM NEW.status AND NEW.status = 'FAILED' THEN
        PERFORM append_deployment_event(NEW.deployment_id, 'INSTANCE_RECOVERY_FAILED', NEW.failure_reason,
            jsonb_build_object('recovery_id', NEW.id, 'instance_id', NEW.instance_id));
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER recoveries_record_events AFTER INSERT OR UPDATE ON recovery_attempts
    FOR EACH ROW EXECUTE FUNCTION record_recovery_events();

INSERT INTO deployment_events (deployment_id, kind, message, metadata)
    SELECT id, 'STATE_SNAPSHOT', 'Deployment existed before event recording was enabled.',
        jsonb_build_object('status', status) FROM deployments ORDER BY created_at, id;

-- +goose Down
LOCK TABLE deployments, recovery_attempts, deployment_events IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM deployment_events) THEN
        RAISE EXCEPTION USING ERRCODE = '55000', MESSAGE = 'Cannot remove persisted deployment events while event history exists.';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TRIGGER recoveries_record_events ON recovery_attempts;
DROP TRIGGER deployments_record_events ON deployments;
DROP FUNCTION record_recovery_events();
DROP FUNCTION record_deployment_events();
DROP FUNCTION append_deployment_event(uuid, text, text, jsonb);
DROP TABLE deployment_events;
