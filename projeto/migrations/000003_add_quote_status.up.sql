ALTER TABLE quotes ADD COLUMN status TEXT NOT NULL DEFAULT 'Pendente';

-- Cotações que já tinham apólice antes desta coluna existir.
UPDATE quotes SET status = 'Efetuado' WHERE insurance_policy_id IS NOT NULL;

-- O status e a apólice mudam sempre juntos.
ALTER TABLE quotes ADD CONSTRAINT quotes_status_matches_policy CHECK (
    (status = 'Pendente' AND insurance_policy_id IS NULL)
    OR (status = 'Efetuado' AND insurance_policy_id IS NOT NULL)
);
