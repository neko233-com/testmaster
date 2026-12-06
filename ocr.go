package main

// OCRWord is one word box returned by the platform OCR engine, in screenshot
// pixels.
type OCRWord struct {
	Text string `json:"text"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
	W    int    `json:"w"`
	H    int    `json:"h"`
}

// OCRLine is a text line with a screenshot-space bounding box. The GUI uses
// these boxes as a visual fallback when uiautomator has no semantics.
type OCRLine struct {
	Text  string    `json:"text"`
	X1    int       `json:"x1"`
	Y1    int       `json:"y1"`
	X2    int       `json:"x2"`
	Y2    int       `json:"y2"`
	Words []OCRWord `json:"words,omitempty"`
}

// OCRResult is the platform OCR output for one screenshot.
type OCRResult struct {
	Engine     string    `json:"engine"`
	Width      int       `json:"width"`
	Height     int       `json:"height"`
	DurationMS int64     `json:"durationMs"`
	Lines      []OCRLine `json:"lines"`
}
