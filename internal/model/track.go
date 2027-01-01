package model

type Track struct {
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	Seconds     int    `json:"seconds"`
	ID          string `json:"id,omitempty"`
	URL         string `json:"url,omitempty"`
	Cover, Date string `json:"-"`
}
