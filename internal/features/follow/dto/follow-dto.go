package dto

import "time"

type (
	// FollowRequest is the body of follow: the author is picked by username.
	FollowRequest struct {
		Username string `json:"username"`
	}
	FollowResponse struct {
		Following bool   `json:"following"`
		Message   string `json:"message"`
	}

	RemoveFollowerResponse struct {
		Message string `json:"message"`
	}

	// FollowStatusResponse answers "am I following this author" (for the button on their page)
	// and carries the author's follower count.
	FollowStatusResponse struct {
		Following bool `json:"following"`
		Followers int  `json:"followers"`
	}

	// FollowListParams pages both lists: "who I follow" and "who follows me".
	FollowListParams struct {
		Limit  int    `json:"limit"`
		Cursor string `json:"cursor"` // followed_at of the last item on the previous page
	}

	// FollowUserItem is one user in either list: an author I follow, or a reader who follows me.
	FollowUserItem struct {
		ID         string    `json:"-"`
		Username   string    `json:"username"`
		ProfileURL string    `json:"profile_url"`
		FollowedAt time.Time `json:"followed_at"`
	}

	FollowListResponse struct {
		Items      []FollowUserItem `json:"items"`
		NextCursor *string          `json:"next_cursor,omitempty"` // nil when there are no more items
		HasMore    bool             `json:"has_more"`
	}
)
