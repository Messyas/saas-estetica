CREATE TABLE IF NOT EXISTS accounts(id bigserial PRIMARY KEY,clinic text NOT NULL,email text UNIQUE NOT NULL,salt bytea NOT NULL,hash bytea NOT NULL);
CREATE TABLE IF NOT EXISTS sessions(token bytea PRIMARY KEY,account bigint REFERENCES accounts ON DELETE CASCADE,expires timestamptz NOT NULL);
CREATE TABLE IF NOT EXISTS attempts(key bytea PRIMARY KEY,n int NOT NULL,until_at timestamptz NOT NULL);
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS email_verified boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS mail_codes(account bigint REFERENCES accounts ON DELETE CASCADE,purpose text,value bytea UNIQUE NOT NULL,expires timestamptz NOT NULL,revision bigint NOT NULL,PRIMARY KEY(account,purpose));
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS factor bytea, ADD COLUMN IF NOT EXISTS last_step bigint DEFAULT -1, ADD COLUMN IF NOT EXISTS google_sub text UNIQUE, ADD COLUMN IF NOT EXISTS revision bigint NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS pending boolean NOT NULL DEFAULT false, ADD COLUMN IF NOT EXISTS setup bytea, ADD COLUMN IF NOT EXISTS setup_until timestamptz;
CREATE TABLE IF NOT EXISTS recovery(account bigint REFERENCES accounts ON DELETE CASCADE, value bytea PRIMARY KEY);
CREATE TABLE IF NOT EXISTS oauth_flow(state bytea PRIMARY KEY, binding bytea NOT NULL, verifier text NOT NULL, nonce text NOT NULL, link bytea, expires timestamptz NOT NULL);
