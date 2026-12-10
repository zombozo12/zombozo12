package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

type stats struct {
	created                                     time.Time
	repos, contributed, stars, forks, followers int
	commits, issues, prs                        int
	streak, longest                             int
	added, deleted                              int
	topLangs                                    []string
}

type client struct{ token string }

func (c client) fetchStats(login string) (stats, error) {
	var s stats
	var repos []string
	var years []int

	cursor := ""
	for {
		var resp struct {
			User struct {
				CreatedAt                 time.Time
				Followers, Issues         struct{ TotalCount int }
				PullRequests              struct{ TotalCount int }
				RepositoriesContributedTo struct{ TotalCount int }
				ContributionsCollection   struct{ ContributionYears []int }
				Repositories              struct {
					TotalCount int
					PageInfo   struct {
						HasNextPage bool
						EndCursor   string
					}
					Nodes []struct {
						NameWithOwner             string
						StargazerCount, ForkCount int
					}
				}
			}
		}
		err := c.graphql(`query($login:String!,$after:String){user(login:$login){
			createdAt followers{totalCount} issues{totalCount} pullRequests{totalCount}
			repositoriesContributedTo(includeUserRepositories:false,contributionTypes:[COMMIT,PULL_REQUEST,ISSUE,REPOSITORY]){totalCount}
			contributionsCollection{contributionYears}
			repositories(ownerAffiliations:OWNER,privacy:PUBLIC,first:100,after:$after){
				totalCount pageInfo{hasNextPage endCursor}
				nodes{nameWithOwner stargazerCount forkCount}}}}`,
			map[string]any{"login": login, "after": nilIfEmpty(cursor)}, &resp)
		if err != nil {
			return s, err
		}
		u := resp.User
		s.created, s.followers, s.repos = u.CreatedAt, u.Followers.TotalCount, u.Repositories.TotalCount
		s.issues, s.prs, s.contributed = u.Issues.TotalCount, u.PullRequests.TotalCount, u.RepositoriesContributedTo.TotalCount
		years = u.ContributionsCollection.ContributionYears
		for _, r := range u.Repositories.Nodes {
			s.stars += r.StargazerCount
			s.forks += r.ForkCount
			repos = append(repos, r.NameWithOwner)
		}
		if !u.Repositories.PageInfo.HasNextPage {
			break
		}
		cursor = u.Repositories.PageInfo.EndCursor
	}

	if err := c.yearly(login, years, &s); err != nil {
		return s, err
	}
	s.added, s.deleted = c.linesOfCode(login, repos)
	return s, nil
}

// yearly reads commits, the contribution calendar (for streaks) and commits
// per repository (for top languages), one contributionsCollection per year.
func (c client) yearly(login string, years []int, s *stats) error {
	var q strings.Builder
	q.WriteString(`query($login:String!){user(login:$login){`)
	for _, y := range years {
		fmt.Fprintf(&q, `y%d:contributionsCollection(from:"%d-01-01T00:00:00Z",to:"%d-12-31T23:59:59Z"){
			totalCommitContributions restrictedContributionsCount
			contributionCalendar{weeks{contributionDays{date contributionCount}}}
			commitContributionsByRepository(maxRepositories:100){repository{primaryLanguage{name}} contributions{totalCount}}}`, y, y, y)
	}
	q.WriteString(`}}`)

	var resp struct {
		User map[string]struct {
			TotalCommitContributions, RestrictedContributionsCount int
			ContributionCalendar                                   struct {
				Weeks []struct {
					ContributionDays []struct {
						Date              string
						ContributionCount int
					}
				}
			}
			CommitContributionsByRepository []struct {
				Repository struct {
					PrimaryLanguage *struct{ Name string }
				}
				Contributions struct{ TotalCount int }
			}
		}
	}
	if err := c.graphql(q.String(), map[string]any{"login": login}, &resp); err != nil {
		return err
	}

	days := map[string]int{}
	langs := map[string]int{}
	for _, y := range resp.User {
		s.commits += y.TotalCommitContributions + y.RestrictedContributionsCount
		for _, w := range y.ContributionCalendar.Weeks {
			for _, d := range w.ContributionDays {
				days[d.Date] = d.ContributionCount
			}
		}
		for _, r := range y.CommitContributionsByRepository {
			if r.Repository.PrimaryLanguage != nil {
				langs[r.Repository.PrimaryLanguage.Name] += r.Contributions.TotalCount
			}
		}
	}
	s.streak, s.longest = streaks(days, time.Now().UTC())
	s.topLangs = top(langs, 4)
	return nil
}

// streaks returns the current run of days with contributions (today may still
// be empty) and the longest run ever.
func streaks(days map[string]int, now time.Time) (current, longest int) {
	var dates []string
	for d := range days {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	run := 0
	for _, d := range dates {
		if days[d] > 0 {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	day := now
	if days[day.Format("2006-01-02")] == 0 {
		day = day.AddDate(0, 0, -1)
	}
	for days[day.Format("2006-01-02")] > 0 {
		current++
		day = day.AddDate(0, 0, -1)
	}
	return current, longest
}

func top(counts map[string]int, n int) []string {
	var names []string
	for k := range counts {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool { return counts[names[i]] > counts[names[j]] })
	return names[:min(n, len(names))]
}

// linesOfCode sums the lines I added and deleted across my public repos,
// using GitHub's contributor statistics (which it computes lazily: the first
// request answers 202 and the numbers arrive a little later).
func (c client) linesOfCode(login string, repos []string) (added, deleted int) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for _, repo := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			var contributors []struct {
				Author struct{ Login string }
				Weeks  []struct{ A, D int }
			}
			for try := 0; try < 10; try++ {
				code, err := c.rest("/repos/"+repo+"/stats/contributors", &contributors)
				if err != nil || code == http.StatusNoContent {
					return
				}
				if code == http.StatusOK {
					break
				}
				time.Sleep(3 * time.Second)
			}
			for _, ct := range contributors {
				if !strings.EqualFold(ct.Author.Login, login) {
					continue
				}
				mu.Lock()
				for _, w := range ct.Weeks {
					added += w.A
					deleted += w.D
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return added, deleted
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (c client) rest(path string, out any) (int, error) {
	req, _ := http.NewRequest("GET", "https://api.github.com"+path, nil)
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, nil
	}
	return res.StatusCode, json.NewDecoder(res.Body).Decode(out)
}

func (c client) graphql(query string, vars map[string]any, out any) error {
	body, _ := json.Marshal(map[string]any{"query": query, "variables": vars})
	req, _ := http.NewRequest("POST", "https://api.github.com/graphql", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("github graphql: %s", res.Status)
	}
	var env struct {
		Data   json.RawMessage
		Errors []struct{ Message string }
	}
	if err := json.NewDecoder(res.Body).Decode(&env); err != nil {
		return err
	}
	if len(env.Errors) > 0 {
		return fmt.Errorf("github graphql: %s", env.Errors[0].Message)
	}
	return json.Unmarshal(env.Data, out)
}
