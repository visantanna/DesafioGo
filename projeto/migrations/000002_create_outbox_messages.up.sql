CREATE TABLE outbox_messages (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    topic       TEXT        NOT NULL,
    message_key TEXT        NOT NULL,
    payload     JSONB       NOT NULL,
    headers     JSONB       NOT NULL, -- contexto do trace da requisição de origem
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    rejected_at TIMESTAMPTZ -- preenchido se o broker nunca aceitará a mensagem
);
