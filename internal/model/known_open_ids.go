package model

import "slices"

// KnownOpenIDs tells the user and the bots apart by open id; every bot app gives the user a different open id.
type KnownOpenIDs struct {
	UserOpenIDs []string
	BotOpenIDs  []string
}

func (k *KnownOpenIDs) IsUser(openID string) bool {
	return k != nil && slices.Contains(k.UserOpenIDs, openID)
}

func (k *KnownOpenIDs) IsBot(openID string) bool {
	return k != nil && slices.Contains(k.BotOpenIDs, openID)
}
