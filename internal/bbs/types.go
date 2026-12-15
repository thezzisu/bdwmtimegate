package bbs

// Types in this file mirror the standard HTTP JSON payloads of the new PKU BDWM BBS.

type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Code != "" {
		return e.Code
	}
	return "BBS API request failed"
}

type AuthFlow struct {
	Token      string `json:"token"`
	IAAA       bool   `json:"iaaa"`
	OTPPending bool   `json:"otpPending"`
}

type AuthNext struct {
	Next string `json:"next"` // "session" or "otp"
}

type Viewer struct {
	CSRF        string `json:"csrf"`
	Stage       string `json:"stage"` // "bbs", "terms", "phone", "identity", "account", "locked"
	UID         *int   `json:"uid"`
	Nickname    string `json:"nickname"`
	Gender      string `json:"gender"`
	Level       int    `json:"level"`
	PostCount   int    `json:"postCount"`
	Unread      int    `json:"unread"`
	HasCorpus   bool   `json:"hasCorpus"`
	OTP         bool   `json:"otp"`
	Onboarded   bool   `json:"onboarded"`
	Shared      bool   `json:"shared"`
}

type Paging struct {
	Page  int  `json:"page"`
	Pages int  `json:"pages"`
	Total int  `json:"total"`
	Size  int  `json:"size"`
	More  bool `json:"more,omitempty"`
}

type AuthorView struct {
	Kind         string `json:"kind"` // member, anonymous, external, deactivated
	UID          *int   `json:"uid"`
	Nickname     string `json:"nickname"`
	Level        int    `json:"level"`
	ArticleCount int    `json:"articleCount"`
	Signed       bool   `json:"signed"`
}

type BoardRef struct {
	ID      int    `json:"id"`
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	EngName string `json:"engName"`
}

type BoardModerator struct {
	UID      int    `json:"uid"`
	Nickname string `json:"nickname"`
}

type BoardLastPost struct {
	TopicID int        `json:"topicId"`
	PostID  int        `json:"postId"`
	Title   string     `json:"title"`
	Author  AuthorView `json:"author"`
	At      string     `json:"at"`
}

type BoardCard struct {
	BoardRef
	Description string           `json:"description"`
	ReadOnly    bool             `json:"readOnly"`
	Moderators  []BoardModerator `json:"moderators"`
	TopicCount  int              `json:"topicCount"`
	PostCount   int              `json:"postCount"`
	Today       int              `json:"today"`
	Favorite    bool             `json:"favorite"`
	Unread      bool             `json:"unread"`
	LastPost    *BoardLastPost   `json:"lastPost"`
}

type BoardSectionRef struct {
	ID   int    `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type BoardSectionCard struct {
	BoardSectionRef
	Hot []BoardRef `json:"hot"`
}

type BoardGroup struct {
	Name   string      `json:"name"`
	Boards []BoardCard `json:"boards"`
}

type BoardDirectory struct {
	Sections []BoardSectionCard `json:"sections"`
	Section  *BoardSectionRef   `json:"section"`
	Hot      []BoardCard        `json:"hot"`
	Groups   []BoardGroup       `json:"groups"`
}

type BoardDuty struct {
	Manage bool `json:"manage"`
	Ban    bool `json:"ban"`
}

type BoardHead struct {
	BoardCard
	Section   *BoardSectionRef `json:"section"`
	Favorites int              `json:"favorites"`
	Online    *int             `json:"online"`
	Unvoted   int              `json:"unvoted"`
	HasPolls  bool             `json:"hasPolls"`
	Duty      BoardDuty        `json:"duty"`
}

type BoardListItem struct {
	TopicID       int         `json:"topicId"`
	PostID        int         `json:"postId"`
	Seq           int         `json:"seq"`
	Title         string      `json:"title"`
	Author        AuthorView  `json:"author"`
	CreatedAt     string      `json:"createdAt"`
	Pinned        bool        `json:"pinned"`
	Marked        bool        `json:"marked"`
	Locked        bool        `json:"locked"`
	NoReply       bool        `json:"noReply"`
	Highlighted   bool        `json:"highlighted"`
	HasAttachment bool        `json:"hasAttachment"`
	Unread        bool        `json:"unread"`
	Status        string      `json:"status"`
	ReplyCount    int         `json:"replyCount"`
	LastPostID    int         `json:"lastPostId"`
	LastAuthor    *AuthorView `json:"lastAuthor"`
	LastAt        string      `json:"lastAt"`
	Words         int         `json:"words"`
	IsReply       bool        `json:"isReply"`
}

type BoardPage struct {
	Board  BoardHead       `json:"board"`
	Access struct {
		Post      bool `json:"post"`
		Anonymous bool `json:"anonymous"`
	} `json:"access"`
	Mode   string          `json:"mode"`   // "topic" or "single"
	Filter *string         `json:"filter"` // nil, "marked", "attachments"
	Paging Paging          `json:"paging"`
	Items  []BoardListItem `json:"items"`
}

type PostAttachment struct {
	ID       int    `json:"id"`
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	IsImage  bool   `json:"isImage"`
	URL      string `json:"url"`
}

type PostQuote struct {
	PostID int      `json:"postId"`
	Author string   `json:"author"`
	Lines  []string `json:"lines"`
	HTML   string   `json:"html"`
	Notice string   `json:"notice"`
}

type PostView struct {
	ID            int              `json:"id"`
	TopicID       int              `json:"topicId"`
	Floor         int              `json:"floor"`
	IsTopic       bool             `json:"isTopic"`
	ParentPostID  *int             `json:"parentPostId"`
	Title         string           `json:"title"`
	HTML          string           `json:"html"`
	Truncated     bool             `json:"truncated"`
	Signature     string           `json:"signature"`
	ASCIIArt      bool             `json:"asciiArt"`
	Withheld      bool             `json:"withheld"`
	Notice        string           `json:"notice"`
	Status        string           `json:"status"`
	HasPublic     bool             `json:"hasPublic"`
	Author        AuthorView       `json:"author"`
	AuthorUID     *int             `json:"authorUid"`
	Anonymous     bool             `json:"anonymous"`
	AuthorOnline  *bool            `json:"authorOnline"`
	IsOp          bool             `json:"isOp"`
	CreatedAt     string           `json:"createdAt"`
	EditedAt      *string          `json:"editedAt"`
	IPRegion      string           `json:"ipRegion"`
	Deleted       bool             `json:"deleted"`
	Quote         *PostQuote       `json:"quote"`
	Excerpt       []string         `json:"excerpt"`
	Attachments   []PostAttachment `json:"attachments"`
	Likes         int              `json:"likes"`
	Dislikes      int              `json:"dislikes"`
	Reaction      string           `json:"reaction"`
	CanReact      bool             `json:"canReact"`
	ShowReactions bool             `json:"showReactions"`
	CanReply      bool             `json:"canReply"`
	CanEdit       bool             `json:"canEdit"`
	CanDelete     bool             `json:"canDelete"`
	CanRestore    bool             `json:"canRestore"`
	Marked        bool             `json:"marked"`
	Highlighted   bool             `json:"highlighted"`
	NoReply       bool             `json:"noReply"`
	Undeletable   bool             `json:"undeletable"`
	CanManage     bool             `json:"canManage"`
}

type TopicInfo struct {
	ID          int    `json:"id"`
	RootPostID  int    `json:"rootPostId"`
	Title       string `json:"title"`
	BoardSlug   string `json:"boardSlug"`
	Locked      bool   `json:"locked"`
	RootNoReply bool   `json:"rootNoReply"`
	Pinned      bool   `json:"pinned"`
	CreatedAt   string `json:"createdAt"`
	ReplyCount  int    `json:"replyCount"`
	Author      string `json:"author"`
}

type ThreadBoard struct {
	BoardRef
	Section *BoardSectionRef `json:"section"`
	NoReply bool             `json:"noReply"`
}

type TopicView struct {
	Topic  TopicInfo   `json:"topic"`
	Board  ThreadBoard `json:"board"`
	Access struct {
		Reply     bool `json:"reply"`
		Anonymous bool `json:"anonymous"`
		Manage    bool `json:"manage"`
		Ban       bool `json:"ban"`
	} `json:"access"`
	TargetPostID *int       `json:"targetPostId"`
	RootQuote    *PostQuote `json:"rootQuote"`
	Paging       Paging     `json:"paging"`
	Posts        []PostView `json:"posts"`
}

type SinglePostView struct {
	Topic struct {
		ID         int    `json:"id"`
		RootPostID int    `json:"rootPostId"`
		Title      string `json:"title"`
		Locked     bool   `json:"locked"`
	} `json:"topic"`
	Board  ThreadBoard `json:"board"`
	Access struct {
		Reply     bool `json:"reply"`
		Anonymous bool `json:"anonymous"`
	} `json:"access"`
	Title      string     `json:"title"`
	Post       PostView   `json:"post"`
	ReplyQuote *PostQuote `json:"replyQuote"`
	PrevPostID *int       `json:"prevPostId"`
	NextPostID *int       `json:"nextPostId"`
}

type EditablePost struct {
	PostID    int              `json:"postId"`
	TopicID   int              `json:"topicId"`
	IsTopic   bool             `json:"isTopic"`
	Title     string           `json:"title"`
	HTML      string           `json:"html"`
	EditStamp string           `json:"editStamp"`
	Attachments []PostAttachment `json:"attachments"`
}

type SubmissionRequest struct {
	Title             string `json:"title"`
	HTML              string `json:"html"`
	MediaIDs          []int  `json:"mediaIds,omitempty"`
	KeepAttachmentIDs []int  `json:"keepAttachmentIds,omitempty"`
	SubmissionKey     string `json:"submissionKey,omitempty"`
	ParentPostID      *int   `json:"parentPostId,omitempty"`
	EditStamp         string `json:"editStamp,omitempty"`
	Signature         any    `json:"signature"` // "none", "random", "keep", or int id
	NotifyReplies     bool   `json:"notifyReplies"`
	Anonymous         bool   `json:"anonymous"`
	NoReply           bool   `json:"noReply"`
}

type SubmissionResult struct {
	TopicID  int    `json:"topicId"`
	PostID   int    `json:"postId"`
	Location string `json:"location"`
}

type ReactionResult struct {
	Likes    int    `json:"likes"`
	Dislikes int    `json:"dislikes"`
	Reaction string `json:"reaction"`
}

type FavoriteResult struct {
	Favorite  bool `json:"favorite"`
	Favorites int  `json:"favorites"`
}

type SignatureOption struct {
	ID    int    `json:"id"`
	Label string `json:"label"`
}

type HomeTopic struct {
	TopicID   int    `json:"topicId"`
	Title     string `json:"title"`
	BoardSlug string `json:"boardSlug"`
	BoardName string `json:"boardName"`
}

type HomePortal struct {
	Title     string      `json:"title"`
	Column    string      `json:"column"`
	BoardSlug string      `json:"boardSlug"`
	Rows      int         `json:"rows"`
	Topics    []HomeTopic `json:"topics"`
}

type HomeView struct {
	TopTen    []HomeTopic  `json:"topTen"`
	Portals   []HomePortal `json:"portals"`
	HotBoards []BoardRef   `json:"hotBoards"`
}

type HotTopic struct {
	HomeTopic
	Author     AuthorView `json:"author"`
	CreatedAt  string     `json:"createdAt"`
	Popularity int        `json:"popularity"`
}

type HotTopicsView struct {
	GeneratedAt string     `json:"generatedAt"`
	Topics      []HotTopic `json:"topics"`
}

type HighlightCrumb struct {
	Title string `json:"title"`
	To    string `json:"to"`
}

type HighlightEntry struct {
	Kind      string      `json:"kind"` // "directory" or "document"
	ID        int         `json:"id"`
	Index     int         `json:"index"`
	Title     string      `json:"title"`
	To        string      `json:"to"`
	Link      bool        `json:"link"`
	Gone      string      `json:"gone"`
	Favorite  bool        `json:"favorite"`
	Author    *AuthorView `json:"author"`
	UpdatedAt string      `json:"updatedAt"`
}

type HighlightDirectoryView struct {
	Paging
	Board       BoardHead        `json:"board"`
	DirectoryID int              `json:"directoryId"`
	Title       string           `json:"title"`
	Path        []HighlightCrumb `json:"path"`
	Entries     []HighlightEntry `json:"entries"`
}

type CorpusView struct {
	Paging
	Owner struct {
		UID      int    `json:"uid"`
		Nickname string `json:"nickname"`
	} `json:"owner"`
	Corpus *struct {
		ID    int    `json:"id"`
		Title string `json:"title"`
	} `json:"corpus"`
	DirectoryID int              `json:"directoryId"`
	Title       string           `json:"title"`
	Path        []HighlightCrumb `json:"path"`
	Entries     []HighlightEntry `json:"entries"`
}

type HighlightDocumentView struct {
	ID         int              `json:"id"`
	Title      string           `json:"title"`
	HTML       string           `json:"html"`
	Truncated  bool             `json:"truncated"`
	LinkTarget string           `json:"linkTarget"`
	Board      *BoardRef        `json:"board"`
	Corpus     *struct {
		UID      int    `json:"uid"`
		Nickname string `json:"nickname"`
		Title    string `json:"title"`
	} `json:"corpus"`
	DirectoryID    int              `json:"directoryId"`
	DirectoryTitle string           `json:"directoryTitle"`
	Path           []HighlightCrumb `json:"path"`
	Previous       *string          `json:"previous"`
	Next           *string          `json:"next"`
	Author         *AuthorView      `json:"author"`
	UpdatedAt      string           `json:"updatedAt"`
	IPRegion       string           `json:"ipRegion"`
	Media          []struct {
		ID        int    `json:"id"`
		Filename  string `json:"filename"`
		URL       string `json:"url"`
		SizeBytes int64  `json:"sizeBytes"`
		IsImage   bool   `json:"isImage"`
	} `json:"media"`
}

type HighlightFavoriteItem struct {
	ID        int    `json:"id"`
	TargetID  int    `json:"targetId"`
	Title     string `json:"title"`
	Place     string `json:"place"`
	To        string `json:"to"`
	UpdatedAt string `json:"updatedAt"`
}

type NotificationItem struct {
	ID         int    `json:"id"`
	EventType  string `json:"eventType"`
	Label      string `json:"label"`
	Summary    string `json:"summary"`
	OriginalTo string `json:"originalTo,omitempty"`
	CreatedAt  string `json:"createdAt"`
	Unread     bool   `json:"unread"`
	Starred    bool   `json:"starred"`
}

type NotificationList struct {
	Items  []NotificationItem `json:"items"`
	Unread int                `json:"unread"`
	Paging Paging             `json:"paging"`
}

type NotificationTarget struct {
	Target *string `json:"target"`
}

type SearchHit struct {
	PostID    int    `json:"postId"`
	IsTopic   bool   `json:"isTopic"`
	Snippet   string `json:"snippet"`
	CreatedAt string `json:"createdAt"`
}

type SearchThread struct {
	TopicID   int         `json:"topicId"`
	Floor     int         `json:"floor"`
	BoardSlug string      `json:"boardSlug"`
	BoardName string      `json:"boardName"`
	Title     string      `json:"title"`
	Replies   int         `json:"replies"`
	Matched   int         `json:"matched"`
	Author    AuthorView  `json:"author"`
	Hits      []SearchHit `json:"hits"`
}

type SearchUser struct {
	Author    AuthorView `json:"author"`
	Following bool       `json:"following"`
}

type SearchHighlight struct {
	ID        int              `json:"id"`
	Kind      string           `json:"kind"`
	Title     string           `json:"title"`
	To        string           `json:"to"`
	Path      []HighlightCrumb `json:"path"`
	Author    *AuthorView      `json:"author"`
	UpdatedAt string           `json:"updatedAt"`
}

type SearchResults struct {
	Paging
	Searched   bool              `json:"searched"`
	Posts      []SearchThread    `json:"posts"`
	Users      []SearchUser      `json:"users"`
	Highlights []SearchHighlight `json:"highlights"`
	Boards     []BoardCard       `json:"boards"`
}

type SearchSuggestions struct {
	Boards []BoardRef `json:"boards"`
	Users  []struct {
		UID      int    `json:"uid"`
		Nickname string `json:"nickname"`
	} `json:"users"`
}

type Relation struct {
	Following bool `json:"following"`
	Blocked   bool `json:"blocked"`
}

type FriendCard struct {
	UID           int        `json:"uid"`
	Author        AuthorView `json:"author"`
	Note          string     `json:"note"`
	Online        *bool      `json:"online"`
	Relation      Relation   `json:"relation"`
	FollowsViewer bool       `json:"followsViewer"`
}

type FriendList struct {
	Mode      string       `json:"mode"`
	Following int          `json:"following"`
	Followers int          `json:"followers"`
	Online    *int         `json:"online"`
	Items     []FriendCard `json:"items"`
	Paging    Paging       `json:"paging"`
}

type PublicProfile struct {
	UID      int    `json:"uid"`
	Nickname string `json:"nickname"`
	Status   string `json:"status"`
	Self     bool   `json:"self"`
	Gender   string `json:"gender"`
	Horoscope string `json:"horoscope"`
	Level    int    `json:"level"`
	Score    int    `json:"score"`
	Activity struct {
		Visits       int     `json:"visits"`
		LastLoginAt  *string `json:"lastLoginAt"`
		LastLogoutAt *string `json:"lastLogoutAt"`
		Online       *bool   `json:"online"`
		RegisteredAt *string `json:"registeredAt"`
		StaySeconds  *int64  `json:"staySeconds"`
	} `json:"activity"`
	ManagedBoards []BoardRef `json:"managedBoards"`
	ArticleCount  int        `json:"articleCount"`
	IPRegion      string     `json:"ipRegion"`
	Bio           string     `json:"bio"`
	Relation      Relation   `json:"relation"`
	Corpus        bool       `json:"corpus"`
}

type LoginEvent struct {
	IP string `json:"ip"`
	At string `json:"at"`
}

type LoginHistory struct {
	Logins         []LoginEvent `json:"logins"`
	PasswordErrors []LoginEvent `json:"passwordErrors"`
}
