package services

import (
	"errors"
	"sort"

	"familyjournal/backend/internal/models"
)

// ErrPermission is returned when the member role does not allow an action.
var ErrPermission = errors.New("permission denied")

// Capability is one permission in the family permission matrix.
type Capability string

const (
	CapJournalRead      Capability = "journal.read"
	CapJournalWrite     Capability = "journal.write"
	CapCalendarRead     Capability = "calendar.read"
	CapCalendarWrite    Capability = "calendar.write"
	CapListsRead        Capability = "lists.read"
	CapListsWrite       Capability = "lists.write"
	CapChildRead        Capability = "child.read"           // full child vault
	CapChildEmergency   Capability = "child.emergency.read" // emergency data and medication only
	CapChildWrite       Capability = "child.write"
	CapDocumentsRead    Capability = "documents.read"
	CapDocumentsWrite   Capability = "documents.write"
	CapDocumentsParents Capability = "documents.parents" // parents-only folders
	CapFinances         Capability = "finances"
	CapCampaignsRead    Capability = "campaigns.read"
	CapCampaignsWrite   Capability = "campaigns.write"
	CapContactsWrite    Capability = "contacts.write"
	CapDiscussionsAll   Capability = "discussions.all" // read every discussion
	CapDiscussionsJoin  Capability = "discussions.join"
	CapHandoversWrite   Capability = "handovers.write"
	CapTimetableWrite   Capability = "timetable.write"
	CapIncidents        Capability = "incidents" // own private log
	CapFamilyManage     Capability = "family.manage"
	CapFamilyInvite     Capability = "family.invite"
	CapShareLinks       Capability = "share.manage"
	CapAI               Capability = "ai.use"
)

var roleCapabilities = map[string][]Capability{
	models.MemberOwner: {
		CapJournalRead, CapJournalWrite, CapCalendarRead, CapCalendarWrite, CapListsRead, CapListsWrite,
		CapChildRead, CapChildEmergency, CapChildWrite, CapDocumentsRead, CapDocumentsWrite, CapDocumentsParents,
		CapFinances, CapCampaignsRead, CapCampaignsWrite, CapContactsWrite, CapDiscussionsAll, CapDiscussionsJoin,
		CapHandoversWrite, CapTimetableWrite, CapIncidents, CapFamilyManage, CapFamilyInvite, CapShareLinks, CapAI,
	},
	models.MemberParent: {
		CapJournalRead, CapJournalWrite, CapCalendarRead, CapCalendarWrite, CapListsRead, CapListsWrite,
		CapChildRead, CapChildEmergency, CapChildWrite, CapDocumentsRead, CapDocumentsWrite, CapDocumentsParents,
		CapFinances, CapCampaignsRead, CapCampaignsWrite, CapContactsWrite, CapDiscussionsAll, CapDiscussionsJoin,
		CapHandoversWrite, CapTimetableWrite, CapIncidents, CapFamilyInvite, CapShareLinks, CapAI,
	},
	models.MemberCaregiver: {
		CapJournalRead, CapJournalWrite, CapCalendarRead, CapCalendarWrite, CapListsRead, CapListsWrite,
		CapChildEmergency, CapDocumentsRead, CapCampaignsRead, CapCampaignsWrite, CapContactsWrite,
		CapDiscussionsJoin, CapHandoversWrite, CapIncidents, CapAI,
	},
	models.MemberViewer: {
		CapJournalRead, CapCalendarRead, CapListsRead, CapDocumentsRead, CapCampaignsRead, CapIncidents,
	},
}

var capabilityIndex = func() map[string]map[Capability]bool {
	idx := map[string]map[Capability]bool{}
	for role, caps := range roleCapabilities {
		idx[role] = map[Capability]bool{}
		for _, c := range caps {
			idx[role][c] = true
		}
	}
	return idx
}()

// Can reports whether the member role grants the capability.
func (a AccessScope) Can(c Capability) bool {
	return capabilityIndex[a.MemberRole][c]
}

// Require returns ErrPermission unless the capability is granted.
func (a AccessScope) Require(c Capability) error {
	if !a.Can(c) {
		return ErrPermission
	}
	return nil
}

// Capabilities lists the capabilities of a member role, sorted.
func Capabilities(memberRole string) []string {
	out := make([]string, 0, len(roleCapabilities[memberRole]))
	for _, c := range roleCapabilities[memberRole] {
		out = append(out, string(c))
	}
	sort.Strings(out)
	return out
}
