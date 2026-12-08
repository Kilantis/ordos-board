-- Proofs became a singleton of their intent (proof schema's own migration):
-- rebuilding that table dropped proof_created_webhooks along with it, since
-- SQLite drops a table's triggers with the table. Restore it, unchanged.
DROP TRIGGER IF EXISTS proof_created_webhooks;
CREATE TRIGGER proof_created_webhooks AFTER INSERT ON proofs
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('proof.id', NEW.id, 'intent.id', NEW.intent), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = 'proof.created';
END;

-- Comments about a proof are no longer their own resource or event family: a
-- comment tagged with a proof (still recorded in its context column) is an
-- ordinary intent.comment now, the same as any other comment on that intent.
DROP TRIGGER IF EXISTS comment_created_webhooks;
CREATE TRIGGER comment_created_webhooks AFTER INSERT ON comments
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('intent.id', CASE WHEN NEW.thread_about = 'intent' THEN NEW.thread_id ELSE '' END, 'topic.id', CASE WHEN NEW.thread_about = 'topic' THEN NEW.thread_id ELSE '' END, 'comment.id', NEW.id, 'proof.id', NEW.context, 'message', NEW.text), NEW.at, NEW.at
 FROM calls WHERE enabled = 1 AND trigger_on = CASE WHEN NEW.thread_about = 'intent' THEN 'intent.comment' WHEN NEW.thread_id = 'roadmap' THEN 'roadmap.message' ELSE 'topic.message' END;
END;

DROP TRIGGER IF EXISTS comment_updated_webhooks;
CREATE TRIGGER comment_updated_webhooks AFTER UPDATE OF text ON comments WHEN NEW.text <> OLD.text
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('intent.id', CASE WHEN NEW.thread_about = 'intent' THEN NEW.thread_id ELSE '' END, 'topic.id', CASE WHEN NEW.thread_about = 'topic' THEN NEW.thread_id ELSE '' END, 'comment.id', NEW.id, 'proof.id', NEW.context, 'message', NEW.text), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = CASE WHEN NEW.thread_about = 'intent' THEN 'intent.comment.updated' WHEN NEW.thread_id = 'roadmap' THEN 'roadmap.message.updated' ELSE 'topic.message.updated' END;
END;

DROP TRIGGER IF EXISTS comment_deleted_webhooks;
CREATE TRIGGER comment_deleted_webhooks AFTER DELETE ON comments
WHEN OLD.thread_about <> 'topic' OR EXISTS (SELECT 1 FROM topics WHERE id = OLD.thread_id)
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('intent.id', CASE WHEN OLD.thread_about = 'intent' THEN OLD.thread_id ELSE '' END, 'topic.id', CASE WHEN OLD.thread_about = 'topic' THEN OLD.thread_id ELSE '' END, 'comment.id', OLD.id, 'proof.id', OLD.context, 'message', OLD.text), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = CASE WHEN OLD.thread_about = 'intent' THEN 'intent.comment.deleted' WHEN OLD.thread_id = 'roadmap' THEN 'roadmap.message.deleted' ELSE 'topic.message.deleted' END;
END;
