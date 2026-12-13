package statuspage

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

// rssItemLimit bounds a feed so a long incident history cannot make the
// document unbounded.
const rssItemLimit = 20

type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title         string    `xml:"title"`
	Link          string    `xml:"link"`
	Description   string    `xml:"description"`
	LastBuildDate string    `xml:"lastBuildDate"`
	Items         []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	PubDate     string `xml:"pubDate"`
	GUID        string `xml:"guid"`
}

// buildFeed turns the incidents of a page into an RSS document. The link of
// every item points at the page itself: an incident has no page of its own.
// Incident descriptions pass through publicMessage like every other public
// rendering, so a check address inside an error cannot ride out in the feed.
func buildFeed(page model.StatusPage, link string, names, targets map[int64]string, incidents []model.Incident, now time.Time) rssFeed {
	channel := rssChannel{
		Title:         page.RSSTitle,
		Link:          link,
		Description:   page.Description,
		LastBuildDate: now.Format(time.RFC1123Z),
	}
	if channel.Title == "" {
		channel.Title = page.Title
	}
	if channel.Description == "" {
		channel.Description = page.Title
	}

	for i, incident := range incidents {
		if i >= rssItemLimit {
			break
		}
		name := names[incident.MonitorID]
		if name == "" {
			name = fmt.Sprintf("monitor %d", incident.MonitorID)
		}
		description := publicMessage(incident.LastError, targets[incident.MonitorID])
		if incident.ResolvedAt != nil {
			description = fmt.Sprintf("Resolved after %s. %s", humanDuration(incident.ResolvedAt.Sub(incident.StartedAt)), description)
		}
		channel.Items = append(channel.Items, rssItem{
			Title:       name + " is down",
			Link:        link,
			Description: description,
			PubDate:     incident.StartedAt.Format(time.RFC1123Z),
			GUID:        fmt.Sprintf("bangzi-incident-%d", incident.ID),
		})
	}
	return rssFeed{Version: "2.0", Channel: channel}
}

// absoluteURL builds the address of a path on this host.
//
// Only the scheme is taken from a proxy header, and only because a TLS
// terminating proxy would otherwise make every feed link point at http. The
// host always comes from the request, so a forged header cannot send a reader
// somewhere else.
func absoluteURL(r *http.Request, path string) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if forwarded := r.Header.Get("X-Forwarded-Proto"); forwarded == "https" || forwarded == "http" {
		scheme = forwarded
	}
	return scheme + "://" + r.Host + path
}
