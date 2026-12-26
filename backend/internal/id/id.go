package id

import "uuid"

func New() string {
	return uuid.NewV7().String()
}
