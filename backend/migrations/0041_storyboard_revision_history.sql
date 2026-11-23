CREATE TABLE creative_storyboard_revisions (
 storyboard_id uuid NOT NULL REFERENCES creative_storyboards(id),
 revision bigint NOT NULL CHECK(revision>0),
 content jsonb NOT NULL,
 confirmed boolean NOT NULL,
 project_revision bigint,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(storyboard_id,revision)
);
