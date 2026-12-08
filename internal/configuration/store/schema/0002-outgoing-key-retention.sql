-- When a key stops signing it keeps being published for a short while, so a
-- token signed just before the rotation is still verifiable at its receiver.
-- An empty value means the key never signed, or signs now.
ALTER TABLE outgoing_keys ADD COLUMN retired TEXT NOT NULL DEFAULT '';
