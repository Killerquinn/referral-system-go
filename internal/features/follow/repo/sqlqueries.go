package repo

const (
	GetUserIDByUsernameQuery = `
	SELECT
		id,
		COALESCE(is_blocked, FALSE)
	FROM
		users
	WHERE
		username = $1
	`

	// ON CONFLICT DO NOTHING: following twice is not an error, the row just stays.
	FollowQuery = `
	INSERT INTO follows (reader_id, author_id)
	VALUES ($1, $2)
	ON CONFLICT DO NOTHING
	`

	UnfollowQuery = `
	DELETE FROM follows
	WHERE reader_id = $1 AND author_id = $2
	`

	IsFollowingQuery = `
	SELECT EXISTS (
		SELECT 1 FROM follows
		WHERE reader_id = $1 AND author_id = $2
	)
	`

	CountFollowersQuery = `
	SELECT COUNT(*)
	FROM follows
	WHERE author_id = $1
	`

	// Authors the reader $1 follows, newest first. Cursor = ($2 followed_at, $3 author id)
	// of the last item on the previous page; $2 NULL = first page.
	ListFollowingQuery = `
	SELECT
		u.id AS id,
		u.username AS username,
		f.followed_at AS followed_at
	FROM follows f
	JOIN users u ON u.id = f.author_id
	WHERE f.reader_id = $1
		AND u.is_blocked IS NOT TRUE
		AND (
			$2::timestamptz IS NULL
			OR (f.followed_at, f.author_id) < ($2, $3)
		)
	ORDER BY f.followed_at DESC, f.author_id DESC
	LIMIT $4
	`

	// Readers who follow the author $1, newest first. Same cursor as above, by reader id.
	ListFollowersQuery = `
	SELECT
		u.id AS id,
		u.username AS username,
		f.followed_at AS followed_at
	FROM follows f
	JOIN users u ON u.id = f.reader_id
	WHERE f.author_id = $1
		AND u.is_blocked IS NOT TRUE
		AND (
			$2::timestamptz IS NULL
			OR (f.followed_at, f.reader_id) < ($2, $3)
		)
	ORDER BY f.followed_at DESC, f.reader_id DESC
	LIMIT $4
	`
)
