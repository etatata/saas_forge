ALTER TABLE merchant_users ADD COLUMN profile_revision bigint NOT NULL DEFAULT 0 CHECK (profile_revision>=0);
CREATE TABLE merchant_avatar_versions (
 id uuid PRIMARY KEY,
 user_id uuid NOT NULL REFERENCES merchant_users(id),
 sha256 text NOT NULL CHECK(length(sha256)=64),
 byte_size bigint NOT NULL CHECK(byte_size>0 AND byte_size<=1048576),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(user_id,id)
);
ALTER TABLE merchant_users ADD COLUMN avatar_version uuid;
ALTER TABLE merchant_users ADD CONSTRAINT merchant_avatar_owned FOREIGN KEY(id,avatar_version) REFERENCES merchant_avatar_versions(user_id,id);
