// Package meeting is patro's domain model: what a recorded meeting is once
// it has been transcribed and understood.
//
// Everything here is plain data with no dependencies — not a bag of shared
// structs, but the vocabulary the rest of the program is written in. It was
// called "types", which described its Go-ness rather than its subject.
package meeting

// Chapter is a single auto-generated chapter of a transcript.
type Chapter struct {
	Headline string
	Gist     string
	Start    int64 // milliseconds
	End      int64 // milliseconds
}

// Utterance is a single speaker turn: diarized Speaker, recognised Identity (empty when unknown), Start..End ms.
type Utterance struct {
	Speaker  string
	Identity string
	Text     string
	Start    int64
	End      int64
}

func (u Utterance) Label() string {
	if u.Identity != "" {
		return u.Identity
	}
	return "Speaker " + u.Speaker
}

// TranscriptResult is the outcome of transcribing one video file.
type TranscriptResult struct {
	ID         string
	Text       string
	Chapters   []Chapter
	Utterances []Utterance
	Language   string
}

// Topic is a knowledge-library topic extracted from a meeting.
type Topic struct {
	Slug    string
	Name    string
	Content string
}

// TopicRef is a lightweight {slug, name} reference to an existing topic file.
type TopicRef struct {
	Slug string
	Name string
}

// ActionItem is a task assigned to a meeting participant.
type ActionItem struct {
	Owner string
	Task  string
}

// AnalysisResult is the structured analysis produced from a transcript.
type AnalysisResult struct {
	Title       string
	Summary     string
	KeyPoints   []string
	Decisions   []string
	ActionItems []ActionItem
	Topics      []Topic
}
