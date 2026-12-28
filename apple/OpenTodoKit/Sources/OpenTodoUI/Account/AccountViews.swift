// 账号 (照 app/lib/ui/account_ui.dart): signing in or registering, the
// signed-in account with how syncing is going, and the row at the bottom
// of the Mac sidebar. The parts here take values and report through
// callbacks; `AccountBound.swift` ties them to `SyncController`.

import OpenTodoData
import OpenTodoDomain
import SwiftUI

// MARK: - Sign in

/// The sign-in / register form's fields. The caller sends the request and
/// passes back `busy` and `error`.
struct SignInFields: View {
    @Environment(\.uiScale) private var s
    @Binding var request: SignInRequest
    let busy: Bool
    let error: String?
    var onSubmit: () -> Void

    @FocusState private var focus: Field?
    private enum Field { case email, password, server }
    /// The password shows as typed, not as dots.
    @State private var showsPassword = false

    // A Mac form shows the field's name beside it, an iPhone form only the
    // prompt: there the prompt has to say what the field is.
    #if os(macOS)
    private static let emailPrompt = "name@example.com"
    private var passwordPrompt: String { request.register ? "至少 8 位" : "必填" }
    #else
    private static let emailPrompt = "邮箱"
    private var passwordPrompt: String { request.register ? "密码（至少 8 位）" : "密码" }
    #endif

    var body: some View {
        Section {
            TextField("邮箱", text: $request.email, prompt: Text(Self.emailPrompt))
                .textContentType(.username)
                #if os(iOS)
                .keyboardType(.emailAddress)
                .textInputAutocapitalization(.never)
                #endif
                .autocorrectionDisabled()
                .focused($focus, equals: .email)
                .submitLabel(.next)
                .onSubmit { focus = .password }
            passwordField
                .textContentType(request.register ? .newPassword : .password)
                #if os(iOS)
                .textInputAutocapitalization(.never)
                #endif
                .autocorrectionDisabled()
                .focused($focus, equals: .password)
                .submitLabel(.go)
                .onSubmit(onSubmit)
                .padding(.trailing, 28 * s)
                .overlay(alignment: .trailing) { passwordEye }
        } header: {
            Picker("", selection: $request.register) {
                Text("登录").tag(false)
                Text("注册").tag(true)
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .fixedSize()
            .frame(maxWidth: .infinity)
            .textCase(nil)
            .padding(.bottom, 6 * s)
        } footer: {
            Group {
                VStack(alignment: .leading, spacing: 6 * s) {
                    if let error {
                        Label(error, systemImage: "exclamationmark.circle.fill")
                            .foregroundStyle(.red)
                            .accessibilityLabel("出错了：\(error)")
                    }
                    if !request.register {
                        Text("登录后，这台设备上已有的任务会合并进账号。")
                    }
                    Text(LocalizedStringKey(AboutInfo.privacyLine))
                        .accessibilityIdentifier("privacy-policy")
                }
            }
            .uiDefaultFont(.subheadline)
        }
        .disabled(busy)
        Section {
            DisclosureGroup("服务器") {
                TextField("服务器地址", text: $request.server, prompt: Text(defaultServerUrl))
                    .textContentType(.URL)
                    #if os(iOS)
                    .keyboardType(.URL)
                    .textInputAutocapitalization(.never)
                    #endif
                    .autocorrectionDisabled()
                    .focused($focus, equals: .server)
            }
        } footer: {
            Group {
                Text("默认是官方的同步服务；自己部署的服务器填它的地址。")
            }
            .uiDefaultFont(.subheadline)
        }
        .disabled(busy)
    }

    @ViewBuilder private var passwordField: some View {
        if showsPassword {
            TextField("密码", text: $request.password, prompt: Text(passwordPrompt))
        } else {
            SecureField("密码", text: $request.password, prompt: Text(passwordPrompt))
        }
    }

    /// Shows what was typed, or hides it again. The two are different
    /// fields, so the focus is moved to the new one. (Hidden again, iOS
    /// starts the password over at the first character typed, as in any
    /// password field one comes back to.)
    private var passwordEye: some View {
        Button {
            let typing = focus == .password
            showsPassword.toggle()
            if typing {
                Task { focus = .password }
            }
        } label: {
            Label(showsPassword ? "隐藏密码" : "显示密码", systemImage: showsPassword ? "eye.slash" : "eye")
                .labelStyle(.iconOnly)
                #if os(iOS)
                // A finger's size; an overlay, it doesn't make the row taller.
                .frame(width: 44, height: 44, alignment: .trailing)
                .contentShape(.rect)
                #endif
        }
        .buttonStyle(.borderless)
        .foregroundStyle(.secondary)
        #if os(macOS)
        .help(showsPassword ? "隐藏密码" : "显示密码")
        #endif
    }
}

/// The submit button: 登录 / 注册并登录, a spinner while it goes.
struct SignInButton: View {
    let request: SignInRequest
    let busy: Bool
    var onSubmit: () -> Void

    var body: some View {
        Button(action: onSubmit) {
            if busy {
                ProgressView().controlSize(.small)
            } else {
                Text(request.submitTitle)
            }
        }
        .disabled(busy)
        .keyboardShortcut(.defaultAction)
    }
}

// MARK: - Signed in

/// The signed-in account: who, how syncing is going, what's waiting, and
/// 立即同步 / 重新登录 / 退出登录 (with the confirmation that says what will be
/// lost) / 删除账号 (with the confirmation that says what is deleted for
/// good).
struct AccountSummary: View {
    @Environment(\.uiScale) private var s
    let account: Account
    let status: SyncStatus
    let progress: SyncReport?
    let pendingChanges: Int
    var attachmentQuota: String? = nil
    let now: Date
    var onSyncNow: () -> Void
    var onSignInAgain: () -> Void
    var onSignOut: () -> Void
    /// The deletion is under way.
    var deleting = false
    /// Why the last deletion failed (nothing was deleted then).
    var deleteError: String?
    var onDeleteAccount: () -> Void = {}

    @State var confirming = false
    @State var confirmingDelete = false

    var body: some View {
        Group { sections }
            .confirmationDialog(SignOutConfirmation.title, isPresented: $confirming, titleVisibility: .visible) {
                Button(SignOutConfirmation.action, role: .destructive, action: onSignOut)
                Button("取消", role: .cancel) {}
            } message: {
                Text(SignOutConfirmation(pendingChanges: pendingChanges).message)
            }
    }

    private var deleteConfirmation: DeleteAccountConfirmation {
        DeleteAccountConfirmation(email: account.email, official: account.serverUrl == defaultServerUrl)
    }

    /// 删除账号 and its confirmation (on a view of its own: two dialogs on one
    /// view don't both show).
    @ViewBuilder private var deleteButton: some View {
        Button(role: .destructive) {
            confirmingDelete = true
        } label: {
            if deleting {
                HStack(spacing: 6 * s) {
                    ProgressView().controlSize(.small)
                    Text("正在删除…")
                }
            } else {
                #if os(macOS)
                Text("删除账号…")
                #else
                Text("删除账号")
                #endif
            }
        }
        .disabled(deleting)
        .accessibilityIdentifier("delete-account")
        .alert(DeleteAccountConfirmation.title, isPresented: $confirmingDelete) {
            Button(DeleteAccountConfirmation.action, role: .destructive, action: onDeleteAccount)
            Button("取消", role: .cancel) {}
        } message: {
            Text(deleteConfirmation.message)
        }
    }

    @ViewBuilder private var deleteErrorLabel: some View {
        if let deleteError {
            Label(deleteError, systemImage: "exclamationmark.circle.fill")
                .foregroundStyle(.red)
                .accessibilityLabel("删除失败：\(deleteError)")
        }
    }

    @ViewBuilder private var sections: some View {
        let line = SyncLine(status, progress: progress, now: now)
        Section {
            HStack(spacing: 12 * s) {
                Image(systemName: "person.crop.circle.fill")
                    .uiFont(size: 40)
                    .foregroundStyle(.white, Palette.accent)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2 * s) {
                    Text(account.email).uiFont(.headline).lineLimit(1).truncationMode(.middle)
                    Text(serverName(account.serverUrl)).uiFont(.subheadline).foregroundStyle(.secondary).lineLimit(1)
                }
            }
            .padding(.vertical, 2 * s)
        }
        Section {
            LabeledContent {
                HStack(spacing: 6 * s) {
                    if status.phase == .syncing {
                        ProgressView().controlSize(.small)
                    } else {
                        Image(systemName: line.symbol).foregroundStyle(line.error ? .red : .secondary)
                    }
                    Text(line.text)
                        .foregroundStyle(line.error ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
                        .multilineTextAlignment(.trailing)
                        .lineLimit(3)
                }
            } label: {
                Text("同步")
            }
            LabeledContent("未同步的改动", value: pendingChanges == 0 ? "没有" : "\(pendingChanges) 条")
            if let attachmentQuota {
                LabeledContent("附件空间", value: attachmentQuota)
            }
            #if os(macOS)
            LabeledContent {
                HStack {
                    if status.error?.isAuth == true { Button("重新登录…", action: onSignInAgain) }
                    Button("立即同步", action: onSyncNow).disabled(status.phase == .syncing)
                }
            } label: {
                Text("改动会在两秒后自动同步，之后每分钟、回到应用时也会同步。")
                    .uiFont(.callout)
                    .foregroundStyle(.secondary)
            }
            #else
            if status.error?.isAuth == true {
                Button("重新登录", action: onSignInAgain)
            }
            Button("立即同步", action: onSyncNow)
                .disabled(status.phase == .syncing)
            #endif
        } footer: {
            Group {
                #if os(macOS)
                VStack(alignment: .trailing, spacing: 6 * s) {
                    HStack {
                        deleteButton
                        Spacer()
                        Button("退出登录…") { confirming = true }
                    }
                    deleteErrorLabel
                }
                .padding(.top, 8 * s)
                #else
                Text("改动会在两秒后自动同步，之后每分钟、回到应用时也会同步。")
                #endif
            }
            .uiDefaultFont(.subheadline)
        }
        #if os(iOS)
        Section {
            Button("退出登录", role: .destructive) { confirming = true }
        }
        Section {
            deleteButton
        } footer: {
            Group {
                if deleteError != nil {
                    deleteErrorLabel
                } else {
                    Text("永久删除这个账号和服务器上它的全部数据。")
                }
            }
            .uiDefaultFont(.subheadline)
        }
        #endif
    }

    private func serverName(_ url: String) -> String {
        url == defaultServerUrl ? "官方同步服务" : url
    }
}

// MARK: - The Mac sidebar's row

/// The bottom of the Mac sidebar: 登录以同步, or the account and its sync
/// state. A click signs in or syncs; the menu has the rest.
struct AccountSidebarRow: View {
    @Environment(\.uiScale) private var s
    let account: Account?
    let status: SyncStatus
    let progress: SyncReport?
    let pendingChanges: Int
    let now: Date
    var onSignIn: () -> Void
    var onSyncNow: () -> Void
    var onSignInAgain: () -> Void
    var onSignOut: () -> Void
    var onShowAccount: () -> Void

    @State private var confirming = false

    var body: some View {
        let line = SyncLine(status, progress: progress, now: now)
        HStack(spacing: 8 * s) {
            Button(action: account == nil ? onSignIn : onSyncNow) {
                HStack(spacing: 8 * s) {
                    icon(line)
                        .frame(width: 22 * s)
                    VStack(alignment: .leading, spacing: 1 * s) {
                        Text(account?.email ?? "登录以同步")
                            .lineLimit(1)
                            .truncationMode(.middle)
                        Text(account == nil ? "在手机和电脑之间同步任务" : line.text)
                            .uiFont(.caption)
                            .foregroundStyle(line.error ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
                            .lineLimit(2)
                    }
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(account == nil ? "登录以同步" : "立即同步")
            if account != nil {
                Menu {
                    Button("立即同步", systemImage: "arrow.triangle.2.circlepath", action: onSyncNow)
                    if status.error?.isAuth == true {
                        Button("重新登录", systemImage: "person.badge.key", action: onSignInAgain)
                    }
                    Button("账号设置…", systemImage: "person.crop.circle", action: onShowAccount)
                    Divider()
                    Button("退出登录…", systemImage: "rectangle.portrait.and.arrow.right", role: .destructive) { confirming = true }
                } label: {
                    Image(systemName: "ellipsis.circle")
                }
                .menuStyle(.button)
                .buttonStyle(.borderless)
                .menuIndicator(.hidden)
                .fixedSize()
                .help("账号")
            }
        }
        .padding(.horizontal, 10 * s)
        .padding(.vertical, 8 * s)
        .accessibilityElement(children: .contain)
        .confirmationDialog(SignOutConfirmation.title, isPresented: $confirming, titleVisibility: .visible) {
            Button(SignOutConfirmation.action, role: .destructive, action: onSignOut)
            Button("取消", role: .cancel) {}
        } message: {
            Text(SignOutConfirmation(pendingChanges: pendingChanges).message)
        }
    }

    @ViewBuilder private func icon(_ line: SyncLine) -> some View {
        if account == nil {
            Image(systemName: "icloud.slash").foregroundStyle(.secondary)
        } else if status.phase == .syncing {
            ProgressView().controlSize(.small)
        } else {
            Image(systemName: line.symbol).foregroundStyle(line.error ? .red : .secondary)
        }
    }
}

/// The row at the top of the iOS settings: the account, like the Apple
/// Account row of the system Settings.
struct AccountSettingsRow: View {
    @Environment(\.uiScale) private var s
    let account: Account?
    let status: SyncStatus
    let progress: SyncReport?
    let now: Date

    var body: some View {
        let line = SyncLine(status, progress: progress, now: now)
        HStack(spacing: 14 * s) {
            Image(systemName: account == nil ? "person.crop.circle" : "person.crop.circle.fill")
                .uiFont(size: 44)
                .foregroundStyle(account == nil ? AnyShapeStyle(.secondary) : AnyShapeStyle(Palette.accent))
                .symbolRenderingMode(.hierarchical)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2 * s) {
                Text(account?.email ?? "登录以同步").uiFont(.title3, weight: .semibold).lineLimit(1).truncationMode(.middle)
                Text(account == nil ? "在手机和电脑之间同步任务" : line.text)
                    .uiFont(.subheadline)
                    .foregroundStyle(line.error ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
                    .lineLimit(2)
            }
        }
        .padding(.vertical, 4 * s)
    }
}
