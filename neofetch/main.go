// Command neofetch draws a neofetch-style card of a GitHub profile as an SVG:
// an ASCII rendering of my logo on the left and live GitHub numbers on the right.
//
//	GITHUB_TOKEN=... go run ./neofetch -user zombozo12 -o neofetch.svg
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

// Tokyo Night palette, to match the other cards on the profile.
const (
	colBg      = "#1a1b27"
	colBorder  = "#2a2e42"
	colFg      = "#a9b1d6"
	colLogo    = "#c0caf5"
	colTitle   = "#7aa2f7"
	colKey     = "#bb9af7"
	colValue   = "#9ece6a"
	colComment = "#565f89"
)

var palette = []string{"#f7768e", "#ff9e64", "#e0af68", "#9ece6a", "#73daca", "#7dcfff", "#7aa2f7", "#bb9af7"}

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
	out := flag.String("o", "neofetch.svg", "output SVG path")
	flag.Parse()

	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		log.Fatal("GITHUB_TOKEN is not set")
	}

	s, err := fetchStats(*user, token)
	if err != nil {
		log.Fatal(err)
	}

	info := []line{
		{title: *user + "@github"},
		{plain: strings.Repeat("-", len(*user)+7)},
		{key: "OS", val: "GitHub · Linux"},
		{key: "Host", val: "wigunarrr.dev"},
		{key: "Kernel", val: "Software Engineer"},
		{key: "Uptime", val: uptime(s.created, time.Now())},
		{key: "Shell", val: "go"},
		{key: "Languages", val: "Go, PHP, TypeScript, Java"},
		{key: "Focus", val: "Backend · APIs · Real-time"},
		{},
		{key: "Repos", val: commas(s.repos)},
		{key: "Stars", val: commas(s.stars)},
		{key: "Commits", val: commas(s.commits)},
		{key: "Followers", val: commas(s.followers)},
		{},
		{colors: true},
	}

	if err := os.WriteFile(*out, render(asciiLogo(18, 36), info), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Println("wrote", *out)
}

type line struct {
	title, plain, key, val string
	colors                 bool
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

func render(art []string, info []line) []byte {
	const (
		fontSize = 14
		lineH    = 20
		charW    = 8.4 // monospace advance at 14px
		padX     = 28
		padY     = 34
	)
	infoX := padX + 40*charW
	rows := max(len(art), len(info))
	width := int(infoX+40*charW) + padX
	height := padY*2 + (rows-1)*lineH

	var b bytes.Buffer
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" xml:space="preserve" width="%d" height="%d" viewBox="0 0 %d %d" font-family="'JetBrains Mono','Fira Code',Consolas,Menlo,monospace" font-size="%d">`+"\n", width, height, width, height, fontSize)
	fmt.Fprintf(&b, `<rect x="0.5" y="0.5" width="%d" height="%d" rx="10" fill="%s" stroke="%s"/>`+"\n", width-1, height-1, colBg, colBorder)
	b.WriteString(`<style>text{white-space:pre}</style>` + "\n")

	artTop := padY + (rows-len(art))*lineH/2
	for i, s := range art {
		fmt.Fprintf(&b, `<text x="%d" y="%d" fill="%s">%s</text>`+"\n", padX, artTop+i*lineH, colLogo, strings.ReplaceAll(esc(s), " ", "\u00a0"))
	}

	infoTop := padY + (rows-len(info))*lineH/2
	for i, l := range info {
		y := infoTop + i*lineH
		switch {
		case l.title != "":
			fmt.Fprintf(&b, `<text x="%.1f" y="%d" fill="%s" font-weight="bold">%s</text>`+"\n", infoX, y, colTitle, esc(l.title))
		case l.plain != "":
			fmt.Fprintf(&b, `<text x="%.1f" y="%d" fill="%s">%s</text>`+"\n", infoX, y, colComment, esc(l.plain))
		case l.key != "":
			fmt.Fprintf(&b, `<text x="%.1f" y="%d" fill="%s"><tspan fill="%s" font-weight="bold">%s</tspan>: <tspan fill="%s">%s</tspan></text>`+"\n",
				infoX, y, colFg, colKey, esc(l.key), colValue, esc(l.val))
		case l.colors:
			for k, c := range palette {
				fmt.Fprintf(&b, `<rect x="%.1f" y="%d" width="%.1f" height="%d" fill="%s"/>`+"\n",
					infoX+float64(k)*3*charW, y-fontSize+2, 3*charW, lineH-2, c)
			}
		}
	}
	b.WriteString("</svg>\n")
	return b.Bytes()
}

func esc(s string) string { return html.EscapeString(s) }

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
