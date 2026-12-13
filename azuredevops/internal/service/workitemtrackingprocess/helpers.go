package workitemtrackingprocess

import (
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
)

// findGroupById walks a FormLayout and returns the Group with the given ID (or nil).
func findGroupById(layout *workitemtrackingprocess.FormLayout, groupId string) *workitemtrackingprocess.Group {
	if layout == nil {
		return nil
	}
	pages := layout.Pages
	if pages == nil {
		return nil
	}
	for _, page := range *pages {
		group := findGroupInPage(&page, groupId)
		if group != nil {
			return group
		}
	}
	return nil
}

func findGroupInPage(page *workitemtrackingprocess.Page, groupId string) *workitemtrackingprocess.Group {
	sections := page.Sections
	if sections == nil {
		return nil
	}
	for _, section := range *sections {
		group := findGroupInSection(&section, groupId)
		if group != nil {
			return group
		}
	}
	return nil
}

func findGroupInSection(section *workitemtrackingprocess.Section, groupId string) *workitemtrackingprocess.Group {
	groups := section.Groups
	if groups == nil {
		return nil
	}
	for _, group := range *groups {
		id := group.Id
		if id == nil {
			continue
		}
		if *id == groupId {
			return &group
		}
	}
	return nil
}

// findControlInGroup returns the Control with the given ID from a Group (or nil).
func findControlInGroup(group *workitemtrackingprocess.Group, controlId string) *workitemtrackingprocess.Control {
	if group == nil || group.Controls == nil {
		return nil
	}
	for _, control := range *group.Controls {
		id := control.Id
		if id == nil {
			continue
		}
		if *id == controlId {
			c := control
			return &c
		}
	}
	return nil
}
