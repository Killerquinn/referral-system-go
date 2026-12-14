

CREATE TABLE users(
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    username VARCHAR(25) NOT NULL UNIQUE, --To-Do: update your database due to field changes
    email VARCHAR(255) NOT NULL UNIQUE,
    hashed_password VARCHAR(255) NOT NULL,
    own_referral_key VARCHAR(255) UNIQUE,
    referred_by_id UUID REFERENCES users(id) ON DELETE SET NULL, --TODO: remove duplicate that already exist in referrals, make referral_owner UNIQUE, rewrite sql queries
    last_time_ref_used TIMESTAMPTZ,
    is_blocked BOOLEAN DEFAULT FALSE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE user_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    refresh_token_hash VARCHAR(255) NOT NULL,
    user_agent VARCHAR(255),
    client_ip VARCHAR(45),
    expires_at TIMESTAMP WITH TIME ZONE NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

CREATE TABLE referrals(
    referral_owner UUID REFERENCES users(id) ON DELETE CASCADE,
    referred_user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    referral_timestamp TIMESTAMPTZ DEFAULT NOW(),
    PRIMARY KEY (referral_owner, referred_user_id)
);

CREATE TABLE giveaways(
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title VARCHAR(255) NOT NULL,
    created_at TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE giveaway_attendee(
    gw_id UUID REFERENCES giveaways(id) ON DELETE CASCADE,
    gw_owner_id UUID REFERENCES users(id) ON DELETE CASCADE,
    gw_user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    gw_won BOOLEAN NOT NULL DEFAULT FALSE,
    joined_at TIMESTAMPTZ DEFAULT NOW(),
    PRIMARY KEY (gw_id, gw_user_id)
);

CREATE INDEX idx_referrals_referrer_joined ON referrals(referral_owner, referral_timestamp);

