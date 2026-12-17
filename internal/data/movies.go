package data

import "time"

type Movie struct {
	ID        int64		`json:"id"`
	CreatedAt time.Time	`json:"-"` // the CreatedAt field isnt relevant to end users thus use '-' to hide it from output
	Title 	  string	`json:"title"`
	Year      int32		`json:"year,omitempty"` // hide this fields if they are empty
	Runtime   int32		`json:"runtime,omitempty,string"` // hide this fields if they are empty. Add the ',string' to force the data to be presentes as a string in JSON output. only works on struct fields with int*, uint*,float* bool types
	Genres    []string	`json:"genres,omitempty"` // hide this fields if they are empty
	Version   int32		`json:"version"`
}