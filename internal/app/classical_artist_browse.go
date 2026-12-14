package app

import (
	"amdl/internal/terminalui"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"amdl/internal/download"
	"github.com/AlecAivazis/survey/v2"
)

var classicalBrowseSelect = func(message string, options []string) (int, error) {
	var choice int
	err := terminalui.AskOne(&survey.Select{Message: message, Options: options, PageSize: 15}, &choice)
	return choice, err
}

type classicalBrowseAction struct {
	URL        string `json:"url"`
	ScreenType string `json:"screenType"`
}
type classicalBrowseItem struct {
	Type     string                `json:"type"`
	ID       string                `json:"id"`
	Title    string                `json:"title"`
	Subtitle string                `json:"subtitle"`
	Opus     string                `json:"opusAndAltTitle"`
	Action   classicalBrowseAction `json:"action"`
}
type classicalBrowsePage struct {
	Items []classicalBrowseItem `json:"items"`
	Next  string                `json:"next"`
	Page  int                   `json:"page"`
	Total int                   `json:"total"`
}
type classicalBrowseScreen struct {
	ScreenType string `json:"screenType"`
	Header     struct {
		Sorting []struct {
			Title  string                `json:"title"`
			Action classicalBrowseAction `json:"action"`
		} `json:"sorting"`
		Filters []struct {
			Action struct {
				Filters []struct {
					Title string `json:"title"`
					List  struct {
						Options []struct {
							Title string `json:"title"`
							URL   string `json:"url"`
						} `json:"options"`
					} `json:"list"`
				} `json:"filters"`
			} `json:"action"`
		} `json:"filters"`
	} `json:"header"`
	Sections []struct {
		Type       string `json:"type"`
		Components []struct {
			Items []classicalBrowseItem `json:"items"`
		} `json:"components"`
	} `json:"sections"`
	FirstPage *classicalBrowsePage  `json:"firstPage"`
	Items     []classicalBrowseItem `json:"items"`
	Next      string                `json:"next"`
	Page      int                   `json:"page"`
}

// fetchClassicalBrowse follows only same-storefront, relative Classical API paths.
func (r *Runner) fetchClassicalBrowse(storefront, path string) (*classicalBrowseScreen, error) {
	if len(storefront) != 2 || storefront[0] < 'a' || storefront[0] > 'z' || storefront[1] < 'a' || storefront[1] > 'z' {
		return nil, fmt.Errorf("invalid storefront")
	}
	ref, err := url.Parse(path)
	if err != nil || ref.IsAbs() || ref.Host != "" || !strings.HasPrefix(ref.Path, "/query/view/"+storefront+"/") || strings.Contains(ref.Path, "..") {
		return nil, fmt.Errorf("invalid Classical navigation path")
	}
	u := &url.URL{Scheme: "https", Host: "classical.music.apple.com", Path: "/api/classical/v10" + ref.Path, RawQuery: ref.RawQuery}
	q := u.Query()
	if r.Config.General.Language != "" {
		q.Set("l", r.Config.General.Language)
	}
	u.RawQuery = q.Encode()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := download.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Classical browsing returned HTTP %d", resp.StatusCode)
	}
	var screen classicalBrowseScreen
	if err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&screen); err != nil {
		return nil, err
	}
	return &screen, nil
}

func findClassicalBrowseLink(s *classicalBrowseScreen, sectionType, screenType string) string {
	for _, section := range s.Sections {
		if section.Type != sectionType {
			continue
		}
		for _, component := range section.Components {
			for _, item := range component.Items {
				if item.Action.ScreenType == screenType && item.Action.URL != "" {
					return item.Action.URL
				}
			}
		}
	}
	return ""
}

// browseClassicalList loads only the current server page and lets the user go back.
func (r *Runner) browseClassicalList(storefront, initial, itemType, label string) (*classicalBrowseItem, error) {
	paths := []string{initial}
	index := 0
	for {
		fmt.Printf("Loading %s page %d...\n", label, index+1)
		s, err := r.fetchClassicalBrowse(storefront, paths[index])
		if err != nil {
			return nil, err
		}
		page := classicalBrowsePage{Items: s.Items, Next: s.Next, Page: s.Page}
		if s.FirstPage != nil {
			page = *s.FirstPage
		}
		var entries []classicalBrowseItem
		var options []string
		for _, item := range page.Items {
			if item.Type != itemType || item.Title == "" || item.Action.URL == "" {
				continue
			}
			entries = append(entries, item)
			desc := item.Subtitle
			if desc == "" {
				desc = item.Opus
			}
			text := item.Title
			if desc != "" {
				text += " — " + desc
			}
			options = append(options, text)
		}
		previous, next := -1, -1
		if index > 0 {
			previous = len(options)
			options = append(options, "← Previous page")
		}
		if page.Next != "" {
			next = len(options)
			options = append(options, "Next page →")
		}
		if len(options) == 0 {
			return nil, fmt.Errorf("no %s were returned", label)
		}
		choice, err := classicalBrowseSelect("Select "+label+" (or change page):", options)
		if err != nil {
			return nil, err
		}
		switch choice {
		case previous:
			index--
		case next:
			if index+1 == len(paths) {
				paths = append(paths, page.Next)
			} else {
				paths[index+1] = page.Next
			}
			index++
		default:
			if choice < 0 || choice >= len(entries) {
				return nil, fmt.Errorf("invalid selection")
			}
			return &entries[choice], nil
		}
	}
}

func mergeClassicalSort(category, sorting string) (string, error) {
	target, err := url.Parse(category)
	if err != nil {
		return "", err
	}
	sortURL, err := url.Parse(sorting)
	if err != nil {
		return "", err
	}
	q := target.Query()
	sq := sortURL.Query()
	for _, key := range []string{"sortBy", "sortOrder"} {
		if sq.Has(key) {
			q.Set(key, sq.Get(key))
		}
	}
	target.RawQuery = q.Encode()
	return target.String(), nil
}

func (r *Runner) browseClassicalArtistRecordings(artistURL string) (string, error) {
	storefront, id := checkUrl(artistURL, "artist")
	if storefront == "" || id == "" {
		return "", fmt.Errorf("invalid Classical artist URL")
	}
	fmt.Println("Loading Classical artist works...")
	artist, err := r.fetchClassicalBrowse(storefront, "/query/view/"+storefront+"/artist/"+url.PathEscape(id))
	if err != nil {
		return "", err
	}
	worksURL := findClassicalBrowseLink(artist, "works", "seeAll")
	if worksURL == "" {
		return "", fmt.Errorf("no browsable Classical works for this artist")
	}
	screen, err := r.fetchClassicalBrowse(storefront, worksURL)
	if err != nil {
		return "", err
	}
	var categories []struct{ Title, URL string }
	for _, filter := range screen.Header.Filters {
		for _, group := range filter.Action.Filters {
			if !strings.EqualFold(group.Title, "Genre") {
				continue
			}
			for _, opt := range group.List.Options {
				if opt.Title != "" && opt.URL != "" {
					categories = append(categories, struct{ Title, URL string }{opt.Title, opt.URL})
				}
			}
		}
	}
	if len(categories) > 0 {
		labels := make([]string, len(categories))
		for i, c := range categories {
			labels[i] = c.Title
		}
		choice, err := classicalBrowseSelect("Select a work category:", labels)
		if err != nil {
			return "", err
		}
		if choice < 0 || choice >= len(categories) {
			return "", fmt.Errorf("invalid category")
		}
		worksURL = categories[choice].URL
	}
	if len(screen.Header.Sorting) > 0 {
		labels := make([]string, 0, len(screen.Header.Sorting))
		var paths []string
		for _, s := range screen.Header.Sorting {
			if s.Title != "" && s.Action.URL != "" {
				labels = append(labels, s.Title)
				paths = append(paths, s.Action.URL)
			}
		}
		if len(labels) > 0 {
			choice, err := classicalBrowseSelect("Sort works by:", labels)
			if err != nil {
				return "", err
			}
			if choice < 0 || choice >= len(paths) {
				return "", fmt.Errorf("invalid sort selection")
			}
			worksURL, err = mergeClassicalSort(worksURL, paths[choice])
			if err != nil {
				return "", err
			}
		}
	}
	work, err := r.browseClassicalList(storefront, worksURL, "work", "a work")
	if err != nil {
		return "", err
	}
	fmt.Println("Loading recordings for", work.Title+"...")
	workScreen, err := r.fetchClassicalBrowse(storefront, work.Action.URL)
	if err != nil {
		return "", err
	}
	recordingsURL := findClassicalBrowseLink(workScreen, "recorded-versions", "seeAll")
	var rec *classicalBrowseItem
	if recordingsURL != "" {
		rec, err = r.browseClassicalList(storefront, recordingsURL, "recording", "a recording")
		if err != nil {
			return "", err
		}
	} else {
		var entries []classicalBrowseItem
		var labels []string
		for _, section := range workScreen.Sections {
			if section.Type != "recorded-versions" {
				continue
			}
			for _, c := range section.Components {
				for _, item := range c.Items {
					if item.Type == "recording" && item.ID != "" {
						entries = append(entries, item)
						labels = append(labels, item.Title+" — "+item.Subtitle)
					}
				}
			}
		}
		if len(entries) == 0 {
			return "", fmt.Errorf("no recordings found for this work")
		}
		choice, err := classicalBrowseSelect("Select a recording:", labels)
		if err != nil {
			return "", err
		}
		if choice < 0 || choice >= len(entries) {
			return "", fmt.Errorf("invalid recording")
		}
		rec = &entries[choice]
	}
	if rec.ID == "" {
		return "", fmt.Errorf("recording has no ID")
	}
	return "https://classical.music.apple.com/" + storefront + "/recording/" + url.PathEscape(rec.ID), nil
}
