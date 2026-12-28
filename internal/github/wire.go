package github

import (
	"strings"
	"time"
)

// node is a pull request as GitHub sends it, of the fields that are asked for.
type node struct {
	ID         string    `json:"id"`
	Number     int       `json:"number"`
	Title      string    `json:"title"`
	URL        string    `json:"url"`
	State      string    `json:"mergeStateStatus"`
	OpenState  string    `json:"state"`
	IsDraft    bool      `json:"isDraft"`
	UpdatedAt  time.Time `json:"updatedAt"`
	CreatedAt  time.Time `json:"createdAt"`
	HeadRef    string    `json:"headRefName"`
	HeadOid    string    `json:"headRefOid"`
	BaseRef    string    `json:"baseRefName"`
	Repository struct {
		Name       string `json:"nameWithOwner"`
		Permission string `json:"viewerPermission"`
		Archived   bool   `json:"isArchived"`
	} `json:"repository"`
	Author *struct {
		Login string `json:"login"`
	} `json:"author"`
	Mergeable string    `json:"mergeable"`
	Decision  string    `json:"reviewDecision"`
	InQueue   bool      `json:"isInMergeQueue"`
	AutoMerge *struct{} `json:"autoMergeRequest"`
	Reviews   struct {
		Nodes []reviewNode `json:"nodes"`
	} `json:"latestOpinionatedReviews"`
	Commits struct {
		Nodes []struct {
			Commit struct {
				Rollup *struct {
					State    string `json:"state"`
					Contexts struct {
						Total int           `json:"totalCount"`
						Nodes []contextNode `json:"nodes"`
					} `json:"contexts"`
				} `json:"statusCheckRollup"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
}

type reviewNode struct {
	State string `json:"state"`
}

// contextNode is a check run or a status of a commit.
type contextNode struct {
	Type string `json:"__typename"`

	Name       string    `json:"name"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	StartedAt  time.Time `json:"startedAt"`
	DetailsURL string    `json:"detailsUrl"`
	Suite      *struct {
		App *struct {
			Slug string `json:"slug"`
		} `json:"app"`
		Run *struct {
			Event    string `json:"event"`
			Workflow *struct {
				Name string `json:"name"`
			} `json:"workflow"`
		} `json:"workflowRun"`
	} `json:"checkSuite"`

	Context   string    `json:"context"`
	State     string    `json:"state"`
	TargetURL string    `json:"targetUrl"`
	CreatedAt time.Time `json:"createdAt"`
}

// key is what one check is known by over its runs.
func (c contextNode) key() string {
	if c.Type == "StatusContext" {
		return "status\x00" + c.Context
	}
	var app, workflow, event string
	if s := c.Suite; s != nil {
		if s.App != nil {
			app = s.App.Slug
		}
		if s.Run != nil {
			event = s.Run.Event
			if s.Run.Workflow != nil {
				workflow = s.Run.Workflow.Name
			}
		}
	}
	return strings.Join([]string{"run", app, workflow, event, c.Name}, "\x00")
}

func (c contextNode) time() time.Time {
	if c.Type == "StatusContext" {
		return c.CreatedAt
	}
	return c.StartedAt
}

func (c contextNode) name() string {
	if c.Type == "StatusContext" {
		return c.Context
	}
	return c.Name
}

func (c contextNode) link() string {
	if c.Type == "StatusContext" {
		return c.TargetURL
	}
	return c.DetailsURL
}
