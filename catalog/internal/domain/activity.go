package domain

// Activity is one line of the activity log: who did what, when, from where. The administrators read it on the
// settings screen; the activity task deletes the lines older than the settings' ActivityDays.
type Activity struct {
	ID     int64  `json:"id"`
	At     int64  `json:"at"`      // Unix seconds
	UserID int64  `json:"user_id"` // 0: nobody logged in (a wrong password)
	User   string `json:"user"`    // the name at the time (the username tried, for a wrong password)
	Kind   string `json:"kind"`    // one of the Activity* kinds
	Disc   string `json:"disc"`    // the disc's id, or ""
	Title  string `json:"title"`   // the disc's title at the time (shown once the disc is gone)
	Detail string `json:"detail"`  // what changed: a user's or a task's name, a session's kind
	Device string `json:"device"`  // the app's device name, for a login
	Addr   string `json:"addr"`    // the client's address
}

// The kinds of activity.
const (
	ActivityLogin          = "login"           // a session opened (Detail: web, app)
	ActivityLoginFailed    = "login_failed"    // a wrong name or password
	ActivityPlay           = "play"            // a disc opened
	ActivityFinished       = "finished"        // a DVD played to its end
	ActivityWatched        = "watched"         // marked watched
	ActivityUnwatched      = "unwatched"       // marked not watched
	ActivityEdit           = "edit"            // a disc's details edited
	ActivityMatch          = "match"           // "Search as": another TMDB or MusicBrainz match
	ActivityEpisodes       = "episodes"        // a disc's episodes set
	ActivityCover          = "cover"           // a disc's cover chosen, uploaded or removed
	ActivitySettings       = "settings"        // the settings saved
	ActivityUserCreated    = "user_created"    // Detail: the account's name
	ActivityUserChanged    = "user_changed"    // Detail: the account's name
	ActivityUserDeleted    = "user_deleted"    // Detail: the account's name
	ActivityInviteCreated  = "invite_created"  // Detail: the name the invitation gives
	ActivityInviteDeleted  = "invite_deleted"  //
	ActivityInviteAccepted = "invite_accepted" // by the new account
	ActivityKeyCreated     = "key_created"     // Detail: the key's name
	ActivityKeyDeleted     = "key_deleted"     //
	ActivityDeviceRemoved  = "device_removed"  // a session ended from the devices' list
	ActivityTaskRun        = "task_run"        // Detail: the task's id
	ActivityBackupRestored = "backup_restored" // Detail: the backup's file ("" for one uploaded)
	ActivityBackupDeleted  = "backup_deleted"  // Detail: the backup's file
)

// ActivityKinds are the kinds, in the order the log's filter lists them.
var ActivityKinds = []string{ActivityLogin, ActivityLoginFailed, ActivityPlay, ActivityFinished, ActivityWatched,
	ActivityUnwatched, ActivityEdit, ActivityMatch, ActivityEpisodes, ActivityCover, ActivitySettings,
	ActivityUserCreated, ActivityUserChanged, ActivityUserDeleted, ActivityInviteCreated, ActivityInviteDeleted,
	ActivityInviteAccepted, ActivityKeyCreated, ActivityKeyDeleted, ActivityDeviceRemoved, ActivityTaskRun, ActivityBackupRestored,
	ActivityBackupDeleted}

// ActivityFilter picks lines of the log: older than Before (an id; 0: the newest), of one user and one kind
// (0 and "": any), Limit at most.
type ActivityFilter struct {
	Before int64
	UserID int64
	Kind   string
	Limit  int
}

// MaxActivityPage is the most lines one read of the log gives.
const MaxActivityPage = 200
