CREATE TABLE quotes (
    id                           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    insurance_policy_id          BIGINT, -- nulo até a apólice ser emitida
    product_id                   UUID           NOT NULL,
    offer_id                     UUID           NOT NULL,
    category                     TEXT           NOT NULL,
    total_monthly_premium_amount NUMERIC(17, 2) NOT NULL,
    total_coverage_amount        NUMERIC(17, 2) NOT NULL,
    coverages                    JSONB          NOT NULL,
    assistances                  JSONB          NOT NULL,
    customer                     JSONB          NOT NULL,
    created_at                   TIMESTAMPTZ    NOT NULL DEFAULT now(),
    updated_at                   TIMESTAMPTZ    NOT NULL DEFAULT now()
);
