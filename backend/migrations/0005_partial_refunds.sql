-- +goose Up
-- Partial refunds: track how much of each payment has been returned.
ALTER TABLE app.payment_intents ADD COLUMN refunded_poisha bigint NOT NULL DEFAULT 0
  CHECK (refunded_poisha >= 0 AND refunded_poisha <= amount_poisha);
UPDATE app.payment_intents SET refunded_poisha = amount_poisha WHERE status = 'refunded';

-- +goose Down
ALTER TABLE app.payment_intents DROP COLUMN refunded_poisha;
