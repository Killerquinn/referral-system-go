CREATE TABLE follows(
    author_id UUID REFERENCES users(id) ON DELETE CASCADE,
    reader_id UUID REFERENCES users(id) ON DELETE CASCADE,
    followed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (author_id, reader_id),
    CHECK (reader_id <> author_id)
);

CREATE INDEX idx_follow_reader_id ON follows(reader_id);

INSERT INTO follows (author_id, reader_id, followed_at)SELECT referral_owner, referred_user_id, referral_timestamp FROM referrals;