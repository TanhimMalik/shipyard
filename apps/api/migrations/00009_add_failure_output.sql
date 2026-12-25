-- +goose Up
ALTER TABLE deployments ADD COLUMN failure_output text
    CONSTRAINT deployments_failure_output_check CHECK (octet_length(failure_output) BETWEEN 1 AND 65536);

-- +goose Down
LOCK TABLE deployments IN ACCESS EXCLUSIVE MODE;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM deployments WHERE failure_output IS NOT NULL) THEN
        RAISE EXCEPTION USING ERRCODE = '55000',
            MESSAGE = 'Cannot remove failure output while saved output exists.';
    END IF;
END;
$$;
-- +goose StatementEnd

ALTER TABLE deployments DROP COLUMN failure_output;
