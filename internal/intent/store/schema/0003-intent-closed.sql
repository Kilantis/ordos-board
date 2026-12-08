-- Closure belongs to the intent, independently of its workflow state.
ALTER TABLE intents ADD COLUMN closed INTEGER NOT NULL DEFAULT 0 CHECK (closed IN (0, 1));
ALTER TABLE process_states DROP COLUMN closed;
