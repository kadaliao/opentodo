// The modules a person can turn on and off in 设置 → 功能模块. The choice is
// kept on this device (`AppSettings.modules`, OpenTodoData); 任务 and 日历
// are always there. The raw values are the keys it is stored under.

public enum FeatureModule: String, Sendable, Hashable, CaseIterable {
    /// 四象限
    case matrix
    /// 专注
    case focus
    /// 习惯
    case habits
    /// 倒数日
    case countdowns
}
