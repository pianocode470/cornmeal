-- Foods Day no longer connects to Claude. The saved import codes and keys go,
-- and files that were waiting for Claude, or that it couldn't read, are read
-- once more by the app itself, which then says why if it can't.
--
-- Recipes Claude read stay as they are, and so does the record of past usage
-- (ai_extractions and the ai_ columns in recipes), which nothing uses now.
DROP TABLE claude_connections;

UPDATE import_files SET status = 'waiting', reason = NULL
    WHERE status IN ('needs_ai', 'reading', 'failed');
