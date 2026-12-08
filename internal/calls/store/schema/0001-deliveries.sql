CREATE TABLE webhook_deliveries (
    id TEXT PRIMARY KEY,
    call_json TEXT NOT NULL,
    values_json TEXT NOT NULL,
    state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending', 'delivered', 'failed')),
    attempts INTEGER NOT NULL DEFAULT 0,
    next_attempt TEXT NOT NULL,
    lease_until TEXT NOT NULL DEFAULT '',
    status INTEGER NOT NULL DEFAULT 0,
    problem TEXT NOT NULL DEFAULT '',
    created TEXT NOT NULL
);
CREATE INDEX webhook_deliveries_due ON webhook_deliveries(state, next_attempt, id);
CREATE INDEX webhook_deliveries_created ON webhook_deliveries(created, id);

-- Events include service accounts. Consumers fetch current source state and decide what to process.
CREATE TRIGGER comment_created_webhooks AFTER INSERT ON comments
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('intent.id', CASE WHEN NEW.thread_about = 'intent' THEN NEW.thread_id ELSE '' END, 'topic.id', CASE WHEN NEW.thread_about = 'topic' THEN NEW.thread_id ELSE '' END, 'comment.id', NEW.id, 'proof.id', NEW.context, 'message', NEW.text), NEW.at, NEW.at
 FROM calls WHERE enabled = 1 AND trigger_on = CASE WHEN NEW.context <> '' THEN 'proof.comment' WHEN NEW.thread_about = 'intent' THEN 'intent.comment' WHEN NEW.thread_id = 'roadmap' THEN 'roadmap.message' ELSE 'topic.message' END;
END;

CREATE TRIGGER comment_updated_webhooks AFTER UPDATE OF text ON comments WHEN NEW.text <> OLD.text
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('intent.id', CASE WHEN NEW.thread_about = 'intent' THEN NEW.thread_id ELSE '' END, 'topic.id', CASE WHEN NEW.thread_about = 'topic' THEN NEW.thread_id ELSE '' END, 'comment.id', NEW.id, 'proof.id', NEW.context, 'message', NEW.text), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = CASE WHEN NEW.context <> '' THEN 'proof.comment.updated' WHEN NEW.thread_about = 'intent' THEN 'intent.comment.updated' WHEN NEW.thread_id = 'roadmap' THEN 'roadmap.message.updated' ELSE 'topic.message.updated' END;
END;

CREATE TRIGGER comment_deleted_webhooks AFTER DELETE ON comments
WHEN OLD.thread_about <> 'topic' OR EXISTS (SELECT 1 FROM topics WHERE id = OLD.thread_id)
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('intent.id', CASE WHEN OLD.thread_about = 'intent' THEN OLD.thread_id ELSE '' END, 'topic.id', CASE WHEN OLD.thread_about = 'topic' THEN OLD.thread_id ELSE '' END, 'comment.id', OLD.id, 'proof.id', OLD.context, 'message', OLD.text), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = CASE WHEN OLD.context <> '' THEN 'proof.comment.deleted' WHEN OLD.thread_about = 'intent' THEN 'intent.comment.deleted' WHEN OLD.thread_id = 'roadmap' THEN 'roadmap.message.deleted' ELSE 'topic.message.deleted' END;
END;

CREATE TRIGGER intent_created_webhooks AFTER INSERT ON intents
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('intent.id', NEW.id), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = 'intent.created';
END;

CREATE TRIGGER intent_updated_webhooks AFTER UPDATE OF title, want, short, document, points, facts, written_by, published ON intents WHEN NEW.title IS NOT OLD.title OR NEW.want IS NOT OLD.want OR NEW.short IS NOT OLD.short OR NEW.document IS NOT OLD.document OR NEW.points IS NOT OLD.points OR NEW.facts IS NOT OLD.facts OR NEW.written_by IS NOT OLD.written_by OR NEW.published IS NOT OLD.published
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('intent.id', NEW.id), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = 'intent.updated';
END;

CREATE TRIGGER state_webhooks AFTER UPDATE OF state ON intents WHEN NEW.state <> OLD.state
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('intent.id', NEW.id), NEW.moved, NEW.moved
 FROM calls WHERE enabled = 1 AND (trigger_on = NEW.state OR trigger_on = 'intent.state.changed');
END;

CREATE TRIGGER intent_archive_webhooks AFTER UPDATE OF archived ON intents WHEN NEW.archived <> OLD.archived
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('intent.id', NEW.id), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = CASE WHEN NEW.archived = 1 THEN 'intent.archived' ELSE 'intent.unarchived' END;
END;

CREATE TRIGGER topic_archive_webhooks AFTER UPDATE OF archived ON topics WHEN NEW.archived <> OLD.archived
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('topic.id', NEW.id), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = CASE WHEN NEW.archived = 1 THEN 'topic.archived' ELSE 'topic.unarchived' END;
END;

CREATE TRIGGER proof_archive_webhooks AFTER UPDATE OF archived ON proofs WHEN NEW.archived <> OLD.archived
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('proof.id', NEW.id, 'intent.id', NEW.intent), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = CASE WHEN NEW.archived = 1 THEN 'proof.archived' ELSE 'proof.unarchived' END;
END;

CREATE TRIGGER topic_created_webhooks AFTER INSERT ON topics
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('topic.id', NEW.id), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = 'topic.created';
END;

CREATE TRIGGER proof_created_webhooks AFTER INSERT ON proofs
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('proof.id', NEW.id, 'intent.id', NEW.intent), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = 'proof.created';
END;

CREATE TRIGGER topic_updated_webhooks AFTER UPDATE OF title ON topics WHEN NEW.title <> OLD.title
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('topic.id', NEW.id), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = 'topic.updated';
END;

CREATE TRIGGER topic_deleted_webhooks AFTER DELETE ON topics
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('topic.id', OLD.id), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = 'topic.deleted';
END;

CREATE TRIGGER dependency_insert_webhooks AFTER INSERT ON intent_dependencies
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('intent.id', NEW.intent), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = 'intent.dependencies.changed';
END;

CREATE TRIGGER dependency_delete_webhooks AFTER DELETE ON intent_dependencies
BEGIN
 INSERT INTO webhook_deliveries(id, call_json, values_json, next_attempt, created)
 SELECT lower(hex(randomblob(16))), json_object('id', id, 'name', name, 'trigger', trigger_on, 'method', method,
  'endpoint', endpoint, 'authentication', authentication, 'audience', audience, 'body', body),
  json_object('intent.id', OLD.intent), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
 FROM calls WHERE enabled = 1 AND trigger_on = 'intent.dependencies.changed';
END;
