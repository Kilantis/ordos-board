-- Positions count from zero, as moves do. Renumber every intent by its current
-- priority order.
UPDATE intents SET position = ordered.rank
FROM (SELECT id, ROW_NUMBER() OVER (ORDER BY position, id) - 1 AS rank FROM intents) AS ordered
WHERE ordered.id = intents.id;
