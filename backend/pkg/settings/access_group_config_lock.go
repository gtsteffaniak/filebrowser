package settings

import "strings"

// ConfigAccessGroupLock is a YAML-pinned source+group binding.
type ConfigAccessGroupLock struct {
	SourceName string
	SourcePath string
	GroupName  string
}

// AccessGroupBindingLockMessage explains Access UI/API lock for YAML accessGroups.
const AccessGroupBindingLockMessage = "this access group binding was set in the config file and cannot be changed here until an admin removes it from the config file"

// RecordConfigAccessGroupLocks captures named accessGroups entries from loaded config.
func RecordConfigAccessGroupLocks() {
	Env.ConfigAccessGroupLocks = nil
	for _, src := range Config.Server.Sources {
		if src == nil {
			continue
		}
		for group := range src.Config.AccessGroups {
			group = strings.TrimSpace(group)
			if group == "" {
				continue
			}
			Env.ConfigAccessGroupLocks = append(Env.ConfigAccessGroupLocks, ConfigAccessGroupLock{
				SourceName: src.Name,
				SourcePath: src.Path,
				GroupName:  group,
			})
		}
	}
}

// AccessGroupBindingLocked reports whether YAML pins this source+group pair.
func AccessGroupBindingLocked(sourceName, groupName string) bool {
	sourceName = strings.TrimSpace(sourceName)
	groupName = strings.TrimSpace(groupName)
	if sourceName == "" || groupName == "" {
		return false
	}
	for _, lock := range Env.ConfigAccessGroupLocks {
		if !strings.EqualFold(lock.GroupName, groupName) {
			continue
		}
		if sourceMatchesAccessGroupLock(sourceName, lock) {
			return true
		}
	}
	return false
}

func sourceMatchesAccessGroupLock(sourceName string, lock ConfigAccessGroupLock) bool {
	if strings.EqualFold(lock.SourceName, sourceName) || lock.SourcePath == sourceName {
		return true
	}
	for _, src := range Config.Server.Sources {
		if src == nil {
			continue
		}
		if src.Name != sourceName && src.Path != sourceName {
			continue
		}
		if strings.EqualFold(lock.SourceName, src.Name) || lock.SourcePath == src.Path {
			return true
		}
	}
	return false
}
