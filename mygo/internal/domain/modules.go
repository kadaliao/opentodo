// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Modules.swift.
//
// The modules a person can turn on and off in 设置 → 功能模块. The choice is
// kept on this device (`AppSettings.modules`, data); 任务 and 日历 are always
// there. The values are the keys it is stored under.

package domain

// FeatureModule is a module that can be turned on and off. Its value is the
// key it is stored under (Swift's raw value).
type FeatureModule string

const (
	// FeatureModuleMatrix is 四象限.
	FeatureModuleMatrix FeatureModule = "matrix"
	// FeatureModuleFocus is 专注.
	FeatureModuleFocus FeatureModule = "focus"
	// FeatureModuleHabits is 习惯.
	FeatureModuleHabits FeatureModule = "habits"
	// FeatureModuleCountdowns is 倒数日.
	FeatureModuleCountdowns FeatureModule = "countdowns"
)

// AllFeatureModules returns every module, in order (Swift's `allCases`).
func AllFeatureModules() []FeatureModule {
	return []FeatureModule{FeatureModuleMatrix, FeatureModuleFocus, FeatureModuleHabits, FeatureModuleCountdowns}
}
