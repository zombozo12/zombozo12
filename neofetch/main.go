// Command neofetch writes a neofetch-style block into the profile README:
// an ASCII rendering of my logo on the left and live GitHub numbers on the
// right, as plain text between the neofetch:start/end markers.
//
//	GITHUB_TOKEN=... go run ./neofetch -user zombozo12 -readme README.md
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	startMarker = "<!-- neofetch:start -->"
	endMarker   = "<!-- neofetch:end -->"
	gap         = 3  // spaces between the logo and the info column
	rowLen      = 56 // width of every info row
	pipeAt      = 33 // column of the "|" in two-column stat rows
)

// row lays out ". Key: ...... value" so every value ends at rowLen.
func row(key, val string) string {
	return ". " + key + ":" + dots(rowLen-2-len(key)-1-width(val)) + val
}

// split lays out two key/value pairs on one row, with "|" at pipeAt.
func split(lk, lv, rk, rv string) string {
	left := ". " + lk + ":" + dots(pipeAt-1-2-len(lk)-1-width(lv)) + lv + " "
	return left + "| " + rk + ":" + dots(rowLen-pipeAt-2-len(rk)-1-width(rv)) + rv
}

// section draws a heading followed by a dashed rule out to rowLen.
func section(title string) string {
	return title + " " + strings.Repeat("-", max(3, rowLen-width(title)-1))
}

// dots fills n columns as " ..... " (always at least one dot).
func dots(n int) string { return " " + strings.Repeat(".", max(1, n-2)) + " " }

func width(s string) int { return utf8.RuneCountInString(s) }

// logo is the outline of my logo (Logo.svg, 200x200 viewBox). Every segment
// in the original path is straight, so the polygon is exact.
var logo = [][2]float64{
	{126, 50.6}, {129.5, 90.2}, {86.1, 86.4}, {89.9, 129.4}, {51.5, 126},
	{49, 145}, {111.4, 151}, {108, 107.5}, {151, 111.3}, {143.5, 49},
}

// Characters from empty to full, used to shade the logo's edges.
const ramp = " .:-=+*#%@"

func main() {
	user := flag.String("user", "zombozo12", "GitHub login")
	readme := flag.String("readme", "README.md", "README to update")
	flag.Parse()

	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		log.Fatal("GITHUB_TOKEN is not set")
	}

	s, err := fetchStats(*user, token)
	if err != nil {
		log.Fatal(err)
	}

	title := *user + "@github"
	info := []string{
		section(title),
		row("OS", "GitHub · Linux"),
		row("Uptime", uptime(s.created, time.Now().UTC())),
		row("Host", "Wiguna R"),
		row("Kernel", "Software Engineer"),
		".",
		row("Languages.Programming", "Go, PHP, TypeScript, Java"),
		row("Languages.Computer", "SQL, YAML, Markdown"),
		".",
		row("Hobbies.Software", "Game Development, Go Development"),
		row("Hobbies.Hardware", "ESP32, Mechanical Keyboards"),
		".",
		section("- Contact"),
		row("Website", "wigunarrr.dev"),
		row("GitHub", "github.com/"+*user),
		".",
		section("- GitHub Stats"),
		split("Repos", commas(s.repos), "Stars", commas(s.stars)),
		split("Commits", commas(s.commits), "Followers", commas(s.followers)),
	}

	block := "```text\n" + sideBySide(asciiLogo(15, 30), info) + "```\n"
	if err := replaceBlock(*readme, block); err != nil {
		log.Fatal(err)
	}
	fmt.Println("updated", *readme)
}

// sideBySide puts the info column to the right of the art, both vertically
// centred against each other.
func sideBySide(art, info []string) string {
	rows := max(len(art), len(info))
	width := 0
	for _, a := range art {
		width = max(width, len(a))
	}
	var b strings.Builder
	for r := 0; r < rows; r++ {
		a := at(art, r-(rows-len(art))/2)
		i := at(info, r-(rows-len(info))/2)
		line := a
		if i != "" {
			line = a + strings.Repeat(" ", width+gap-len(a)) + i
		}
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	return b.String()
}

func at(lines []string, i int) string {
	if i < 0 || i >= len(lines) {
		return ""
	}
	return lines[i]
}

// replaceBlock swaps whatever sits between the markers in the README.
func replaceBlock(path, block string) error {
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(src)
	start, end := strings.Index(text, startMarker), strings.Index(text, endMarker)
	if start < 0 || end < start {
		return fmt.Errorf("%s: missing %s / %s markers", path, startMarker, endMarker)
	}
	text = text[:start+len(startMarker)] + "\n" + block + text[end:]
	return os.WriteFile(path, []byte(text), 0o644)
}

// asciiLogo rasterises the logo polygon into rows×cols characters, sampling
// each cell 4×4 times so the slanted edges get softer characters.
func asciiLogo(rows, cols int) []string {
	const pad, size, ss = 44.0, 112.0, 4 // crop the 200x200 box to the shape
	out := make([]string, rows)
	for r := 0; r < rows; r++ {
		var b strings.Builder
		for c := 0; c < cols; c++ {
			hits := 0
			for i := 0; i < ss; i++ {
				for j := 0; j < ss; j++ {
					x := pad + (float64(c)+(float64(j)+0.5)/ss)*size/float64(cols)
					y := pad + (float64(r)+(float64(i)+0.5)/ss)*size/float64(rows)
					if inside(x, y) {
						hits++
					}
				}
			}
			b.WriteByte(ramp[hits*(len(ramp)-1)/(ss*ss)])
		}
		out[r] = strings.TrimRight(b.String(), " ")
	}
	return out
}

func inside(x, y float64) bool {
	in := false
	for i, j := 0, len(logo)-1; i < len(logo); j, i = i, i+1 {
		x1, y1, x2, y2 := logo[i][0], logo[i][1], logo[j][0], logo[j][1]
		if (y1 > y) != (y2 > y) && x < (x2-x1)*(y-y1)/(y2-y1)+x1 {
			in = !in
		}
	}
	return in
}

func commas(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func uptime(from, to time.Time) string {
	y, m, d := to.Year()-from.Year(), int(to.Month()-from.Month()), to.Day()-from.Day()
	if d < 0 {
		m--
		d += time.Date(to.Year(), to.Month(), 0, 0, 0, 0, 0, time.UTC).Day()
	}
	if m < 0 {
		y--
		m += 12
	}
	return fmt.Sprintf("%s, %s, %s", plural(y, "year"), plural(m, "month"), plural(d, "day"))
}

func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

// --- GitHub GraphQL ---------------------------------------------------------

type stats struct {
	created                          time.Time
	repos, stars, commits, followers int
}

func fetchStats(login, token string) (stats, error) {
	var s stats
	var years []int

	cursor := ""
	for {
		var resp struct {
			User struct {
				CreatedAt               time.Time
				Followers               struct{ TotalCount int }
				ContributionsCollection struct{ ContributionYears []int }
				Repositories            struct {
					TotalCount int
					PageInfo   struct {
						HasNextPage bool
						EndCursor   string
					}
					Nodes []struct {
						StargazerCount int
					}
				}
			}
		}
		err := graphql(token, `query($login:String!,$after:String){user(login:$login){
			createdAt followers{totalCount} contributionsCollection{contributionYears}
			repositories(ownerAffiliations:OWNER,privacy:PUBLIC,first:100,after:$after){
				totalCount pageInfo{hasNextPage endCursor}
				nodes{stargazerCount}}}}`,
			map[string]any{"login": login, "after": nilIfEmpty(cursor)}, &resp)
		if err != nil {
			return s, err
		}
		u := resp.User
		s.created, s.followers, s.repos = u.CreatedAt, u.Followers.TotalCount, u.Repositories.TotalCount
		years = u.ContributionsCollection.ContributionYears
		for _, r := range u.Repositories.Nodes {
			s.stars += r.StargazerCount
		}
		if !u.Repositories.PageInfo.HasNextPage {
			break
		}
		cursor = u.Repositories.PageInfo.EndCursor
	}

	// Commits: one contributionsCollection per year, all in a single query.
	var q strings.Builder
	q.WriteString(`query($login:String!){user(login:$login){`)
	for _, y := range years {
		fmt.Fprintf(&q, `y%d:contributionsCollection(from:"%d-01-01T00:00:00Z",to:"%d-12-31T23:59:59Z"){totalCommitContributions restrictedContributionsCount}`, y, y, y)
	}
	q.WriteString(`}}`)
	var cresp struct {
		User map[string]struct{ TotalCommitContributions, RestrictedContributionsCount int }
	}
	if err := graphql(token, q.String(), map[string]any{"login": login}, &cresp); err != nil {
		return s, err
	}
	for _, c := range cresp.User {
		s.commits += c.TotalCommitContributions + c.RestrictedContributionsCount
	}

	return s, nil
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func graphql(token, query string, vars map[string]any, out any) error {
	body, _ := json.Marshal(map[string]any{"query": query, "variables": vars})
	req, _ := http.NewRequest("POST", "https://api.github.com/graphql", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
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
