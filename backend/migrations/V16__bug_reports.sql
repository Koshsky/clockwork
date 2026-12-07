CREATE TABLE bug_reports (
    id BIGSERIAL PRIMARY KEY,
    author_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    client_report_id UUID NOT NULL,
    content_hash BYTEA NOT NULL CHECK (octet_length(content_hash) = 32),
    description TEXT NOT NULL CHECK (char_length(description) BETWEEN 1 AND 2000),
    steps TEXT NOT NULL CHECK (char_length(steps) BETWEEN 1 AND 4000),
    diagnostics JSONB NOT NULL CHECK (jsonb_typeof(diagnostics) = 'object'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (author_id, client_report_id)
);

CREATE INDEX bug_reports_created_at_id_idx ON bug_reports (created_at DESC, id DESC);
CREATE INDEX bug_reports_author_created_at_idx ON bug_reports (author_id, created_at);

INSERT INTO rbac_route_policies (name, kind, params)
VALUES ('bugreport.view', 'any_capability', '{"permissions":["bug_reports/view"]}');
