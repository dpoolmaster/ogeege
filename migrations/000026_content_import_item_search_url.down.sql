UPDATE content.import_items
SET source_url = replace(replace(source_url, '&search=1', ''), '&pagesize=10', '')
WHERE source_url LIKE '%/bank/questions.php?%'
  AND source_url LIKE '%qid=%'
  AND position('search=1' in source_url) > 0;