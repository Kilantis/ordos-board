-- Record events in the mutation transaction, then queue their webhook deliveries.

ALTER TABLE notifications ADD COLUMN values_json TEXT NOT NULL DEFAULT '{}';

DROP TRIGGER IF EXISTS comment_created_webhooks;

DROP TRIGGER IF EXISTS comment_updated_webhooks;

DROP TRIGGER IF EXISTS comment_deleted_webhooks;

DROP TRIGGER IF EXISTS intent_created_webhooks;

DROP TRIGGER IF EXISTS intent_updated_webhooks;

DROP TRIGGER IF EXISTS state_webhooks;

DROP TRIGGER IF EXISTS intent_archive_webhooks;

DROP TRIGGER IF EXISTS topic_archive_webhooks;

DROP TRIGGER IF EXISTS proof_archive_webhooks;

DROP TRIGGER IF EXISTS topic_created_webhooks;

DROP TRIGGER IF EXISTS proof_created_webhooks;

DROP TRIGGER IF EXISTS topic_updated_webhooks;

DROP TRIGGER IF EXISTS topic_deleted_webhooks;

DROP TRIGGER IF EXISTS dependency_insert_webhooks;

DROP TRIGGER IF EXISTS dependency_delete_webhooks;

CREATE TRIGGER comment_created_notifications AFTER INSERT ON comments
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), CASE WHEN NEW.thread_about = 'intent' THEN 'intent.comment' WHEN NEW.thread_id = 'roadmap' THEN 'roadmap.message' ELSE 'topic.message' END, CASE WHEN NEW.thread_about = 'intent' THEN NEW.thread_id END, COALESCE(NULLIF(NEW.author_name, ''), 'Somebody') || ' said: ' || substr(trim(NEW.text), 1, 240) || CASE WHEN length(trim(NEW.text)) > 240 THEN '…' ELSE '' END, NEW.at, json_object('intent.id', CASE WHEN NEW.thread_about = 'intent' THEN NEW.thread_id ELSE '' END, 'topic.id', CASE WHEN NEW.thread_about = 'topic' THEN NEW.thread_id ELSE '' END, 'comment.id', NEW.id, 'proof.id', NEW.context, 'message', NEW.text));
 INSERT INTO notification_reading(account, notification, at)
 SELECT NEW.author, id, NEW.at FROM notifications WHERE rowid = last_insert_rowid();
END;

CREATE TRIGGER comment_updated_notifications AFTER UPDATE OF text ON comments WHEN NEW.text <> OLD.text
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), CASE WHEN NEW.thread_about = 'intent' THEN 'intent.comment.updated' WHEN NEW.thread_id = 'roadmap' THEN 'roadmap.message.updated' ELSE 'topic.message.updated' END, CASE WHEN NEW.thread_about = 'intent' THEN NEW.thread_id END, COALESCE(NULLIF(NEW.author_name, ''), 'Somebody') || ' edited a comment: ' || substr(trim(NEW.text), 1, 240) || CASE WHEN length(trim(NEW.text)) > 240 THEN '…' ELSE '' END, NEW.edited, json_object('intent.id', CASE WHEN NEW.thread_about = 'intent' THEN NEW.thread_id ELSE '' END, 'topic.id', CASE WHEN NEW.thread_about = 'topic' THEN NEW.thread_id ELSE '' END, 'comment.id', NEW.id, 'proof.id', NEW.context, 'message', NEW.text));
END;

CREATE TRIGGER comment_deleted_notifications AFTER DELETE ON comments
WHEN OLD.thread_about <> 'topic' OR EXISTS (SELECT 1 FROM topics WHERE id = OLD.thread_id)
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), CASE WHEN OLD.thread_about = 'intent' THEN 'intent.comment.deleted' WHEN OLD.thread_id = 'roadmap' THEN 'roadmap.message.deleted' ELSE 'topic.message.deleted' END, CASE WHEN OLD.thread_about = 'intent' THEN OLD.thread_id END, COALESCE(NULLIF(OLD.author_name, ''), 'Somebody') || ' deleted a comment: ' || substr(trim(OLD.text), 1, 240) || CASE WHEN length(trim(OLD.text)) > 240 THEN '…' ELSE '' END, strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), json_object('intent.id', CASE WHEN OLD.thread_about = 'intent' THEN OLD.thread_id ELSE '' END, 'topic.id', CASE WHEN OLD.thread_about = 'topic' THEN OLD.thread_id ELSE '' END, 'comment.id', OLD.id, 'proof.id', OLD.context, 'message', OLD.text));
END;

CREATE TRIGGER intent_created_notifications AFTER INSERT ON intents
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), 'intent.created', NEW.id, 'Created', NEW.updated, json_object('intent.id', NEW.id));
END;

CREATE TRIGGER intent_updated_notifications AFTER UPDATE OF title, want, short, document, points, facts, written_by, published ON intents WHEN NEW.title IS NOT OLD.title OR NEW.want IS NOT OLD.want OR NEW.short IS NOT OLD.short OR NEW.document IS NOT OLD.document OR NEW.points IS NOT OLD.points OR NEW.facts IS NOT OLD.facts OR NEW.written_by IS NOT OLD.written_by OR NEW.published IS NOT OLD.published
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), 'intent.updated', NEW.id, 'Updated', NEW.updated, json_object('intent.id', NEW.id));
END;

CREATE TRIGGER state_notifications AFTER UPDATE OF state ON intents WHEN NEW.state <> OLD.state
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), 'intent.state.changed', NEW.id, 'Moved from ' || OLD.state || ' to ' || NEW.state, NEW.moved, json_object('intent.id', NEW.id));
END;

CREATE TRIGGER topic_archive_notifications AFTER UPDATE OF archived ON topics WHEN NEW.archived <> OLD.archived
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), CASE WHEN NEW.archived = 1 THEN 'topic.archived' ELSE 'topic.unarchived' END, NULL, CASE WHEN NEW.archived = 1 THEN 'Archived: ' ELSE 'Reopened: ' END || NEW.title, NEW.updated, json_object('topic.id', NEW.id));
END;

CREATE TRIGGER topic_created_notifications AFTER INSERT ON topics
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), 'topic.created', NULL, 'Started: ' || NEW.title, NEW.updated, json_object('topic.id', NEW.id));
END;

CREATE TRIGGER proof_created_notifications AFTER INSERT ON proofs
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), 'proof.created', NEW.intent, 'Proof recorded: ' || NEW.title || ' (' || NEW.verdict || ')', NEW.recorded, json_object('proof.id', NEW.id, 'intent.id', NEW.intent));
END;

CREATE TRIGGER proof_replaced_notifications AFTER UPDATE ON proofs WHEN NEW.id <> OLD.id
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), 'proof.created', NEW.intent, 'Proof recorded: ' || NEW.title || ' (' || NEW.verdict || ')', NEW.recorded, json_object('proof.id', NEW.id, 'intent.id', NEW.intent));
END;

CREATE TRIGGER topic_updated_notifications AFTER UPDATE OF title ON topics WHEN NEW.title <> OLD.title
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), 'topic.updated', NULL, 'Updated: ' || NEW.title, NEW.updated, json_object('topic.id', NEW.id));
END;

CREATE TRIGGER topic_deleted_notifications AFTER DELETE ON topics
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), 'topic.deleted', NULL, 'Deleted: ' || OLD.title, strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), json_object('topic.id', OLD.id));
END;

CREATE TRIGGER dependency_insert_notifications AFTER INSERT ON intent_dependencies
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), 'intent.dependencies.changed', NEW.intent, 'Dependencies changed', NEW.created, json_object('intent.id', NEW.intent));
END;

CREATE TRIGGER dependency_delete_notifications AFTER DELETE ON intent_dependencies
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), 'intent.dependencies.changed', OLD.intent, 'Dependencies changed', strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), json_object('intent.id', OLD.intent));
END;

CREATE TRIGGER run_created_notifications AFTER INSERT ON runs WHEN NEW.request <> '' AND instr(lower(NEW.request), 'draft') = 0
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), 'run.mergeRequest.ready', NEW.intent, 'Merge request ready for review: ' || NEW.request, NEW.reported, json_object('intent.id', NEW.intent, 'run.id', NEW.id));
END;

CREATE TRIGGER run_updated_notifications AFTER UPDATE OF request ON runs WHEN NEW.request <> '' AND instr(lower(NEW.request), 'draft') = 0 AND (OLD.request = '' OR instr(lower(OLD.request), 'draft') > 0)
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), 'run.mergeRequest.ready', NEW.intent, 'Merge request ready for review: ' || NEW.request, NEW.reported, json_object('intent.id', NEW.intent, 'run.id', NEW.id));
END;

CREATE TRIGGER notification_webhooks AFTER INSERT ON notifications
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  NEW.values_json, NEW.at, NEW.at
 FROM calls WHERE enabled = 1 AND (trigger_on = NEW.kind OR
  (NEW.kind = 'intent.state.changed' AND trigger_on = (SELECT state FROM intents WHERE id = NEW.intent)));
END;

CREATE TRIGGER intent_closure_notifications AFTER UPDATE OF closed ON intents WHEN NEW.closed <> OLD.closed
BEGIN
 INSERT INTO notifications(id, kind, intent, summary, at, values_json)
 VALUES (lower(hex(randomblob(16))), CASE WHEN NEW.closed = 1 THEN 'intent.closed' ELSE 'intent.opened' END,
  NEW.id, CASE WHEN NEW.closed = 1 THEN 'Closed' ELSE 'Reopened' END, NEW.updated, json_object('intent.id', NEW.id));
END;
