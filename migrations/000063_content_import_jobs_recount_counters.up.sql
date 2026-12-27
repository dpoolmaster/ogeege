-- Пересчитывает счётчики работ импорта по фактическим статусам элементов.
UPDATE content.import_jobs j
SET processed = c.processed,
    verified = c.verified,
    needs_review = c.needs_review,
    failed = c.failed
FROM (
    SELECT
        j.id,
        count(i.id) FILTER (
            WHERE i.status IN ('verified', 'imported', 'duplicate', 'needs_review', 'failed')
        ) AS processed,
        count(i.id) FILTER (WHERE i.status IN ('verified', 'imported')) AS verified,
        count(i.id) FILTER (WHERE i.status = 'needs_review') AS needs_review,
        count(i.id) FILTER (WHERE i.status = 'failed') AS failed
    FROM content.import_jobs j
    LEFT JOIN content.import_items i ON i.job_id = j.id
    GROUP BY j.id
) c
WHERE j.id = c.id;
