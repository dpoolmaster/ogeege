-- Связи номеров КИМ учебного года с кодами проверяемых элементов содержания ФОП.
-- Снимок года привязан к конкретной редакции ФОП (fop_documents).
CREATE TABLE content.kim_content_elements (
    id              uuid PRIMARY KEY,
    exam_year_id    uuid NOT NULL,
    kim_number      integer NOT NULL,
    fop_document_id uuid NOT NULL,
    content_code    text NOT NULL,
    CONSTRAINT kim_content_elements_kim_number_check CHECK (kim_number > 0),
    CONSTRAINT kim_content_elements_content_code_check CHECK (btrim(content_code) <> ''),
    CONSTRAINT kim_content_elements_kim_fk
        FOREIGN KEY (exam_year_id, kim_number)
        REFERENCES content.kim_numbers (exam_year_id, number) ON DELETE CASCADE,
    CONSTRAINT kim_content_elements_fop_document_fk
        FOREIGN KEY (fop_document_id)
        REFERENCES content.fop_documents (id) ON DELETE RESTRICT,
    CONSTRAINT kim_content_elements_pair_unique UNIQUE (exam_year_id, kim_number, content_code)
);

CREATE INDEX kim_content_elements_fop_code_idx
    ON content.kim_content_elements (fop_document_id, content_code);

-- Ускоряет поиск кодов узлов при подборе редакции ФОП и проверке ссылок.
CREATE INDEX fop_nodes_code_idx ON content.fop_nodes (code);
