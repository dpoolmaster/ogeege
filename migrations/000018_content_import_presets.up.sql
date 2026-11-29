CREATE TABLE content.import_presets (
    exam_id      uuid PRIMARY KEY REFERENCES content.exams (id) ON DELETE CASCADE,
    source_bank  text NOT NULL,
    project_guid text NOT NULL DEFAULT '',
    list_url     text NOT NULL DEFAULT '',
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT import_presets_bank_check CHECK (source_bank IN ('ege', 'oge'))
);
