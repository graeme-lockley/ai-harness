package api

import "github.com/google/uuid"

// ID converts a server-generated id string to its wire UUID. Ids come from the store and are
// always valid; anything else maps to the zero UUID.
func ID(s string) uuid.UUID {
	u, _ := uuid.Parse(s)
	return u
}
