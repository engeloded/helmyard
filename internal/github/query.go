package github

const (
	// wanted is how many of each list are asked for, and batch how many are read in one request:
	// GitHub ends a query after about 10 seconds, and 10 take 2 to 4.
	wanted = 50
	batch  = 10
	// asked is the search of the reviews that ask the user personally.
	asked = "is:pr is:open user-review-requested:@me archived:false sort:updated-desc"
)

// listQuery says what there is. It is light.
const listQuery = `query($asked:String!,$n:Int!){
  rateLimit{remaining resetAt}
  viewer{login pullRequests(first:$n,states:OPEN,orderBy:{field:UPDATED_AT,direction:DESC}){totalCount nodes{id repository{isArchived}}}}
  asked: search(type:ISSUE,query:$asked,first:$n){issueCount nodes{... on PullRequest{
    id number title url isDraft createdAt updatedAt headRefName baseRefName repository{nameWithOwner} author{login}}}}
}`

// detailQuery reads the user's own, a batch at a time.
const detailQuery = `query($ids:[ID!]!){rateLimit{remaining resetAt} nodes(ids:$ids){...pr}}
fragment pr on PullRequest{
  id number title url state isDraft createdAt updatedAt headRefName headRefOid baseRefName
  repository{nameWithOwner viewerPermission} author{login}
  mergeable mergeStateStatus reviewDecision isInMergeQueue autoMergeRequest{enabledAt}
  latestOpinionatedReviews(first:20,writersOnly:true){nodes{state}}
  commits(last:1){nodes{commit{statusCheckRollup{state contexts(first:100){totalCount nodes{__typename
    ... on CheckRun{name status conclusion startedAt detailsUrl checkSuite{app{slug} workflowRun{event workflow{name}}}}
    ... on StatusContext{context state targetUrl createdAt}}}}}}}
}`
