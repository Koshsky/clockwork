ALTER TABLE bug_reports
    ADD COLUMN anonymous BOOLEAN NOT NULL DEFAULT FALSE,
    ADD CONSTRAINT bug_reports_anonymous_without_author CHECK (NOT anonymous OR author_id IS NULL);

CREATE UNIQUE INDEX bug_reports_anonymous_client_report_idx
    ON bug_reports (client_report_id) WHERE anonymous;
