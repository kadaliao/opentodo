package ui

// openSettings is ShellActions.Settings: 设置 on the tab named (the Swift
// app's `settings:<tab>` routes).
func (st *shellState) openSettings(name string) {
	tab := map[string]int{
		"general": settingsGeneral, "tasks": settingsTasks, "notifications": settingsNotifications,
		"assistant": settingsAI, "account": settingsAccount, "about": settingsAbout,
	}[name]
	st.set.openAt(tab)
}
