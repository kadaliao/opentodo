package ui

// 账号 (AccountViews.swift, AccountBound.swift, AccountPresentation.swift):
// signing in or registering, the signed-in account with how syncing is
// going, and signing in again when the server no longer takes the token.
// The parts take plain values (AccountState) and act through AccountModel;
// internal/app ties them to the sync controller. 设置 shows them (its 账号
// tab on a desktop, a pushed screen on a phone), and the sidebar's foot
// opens it there.

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// AccountModel is the account and what can be done with it.
type AccountModel struct {
	// State is what the screens show; it follows what the function reads.
	State func() AccountState
	// SignIn signs in or registers, off the main thread; done runs on the
	// main thread with "" once signed in, or the message to show.
	SignIn func(r SignInRequest, done func(problem string))
	// SyncNow asks for a sync now (立即同步).
	SyncNow func()
	// SignOut signs out and clears this device's data (after 退出登录？).
	SignOut func()
	// DefaultServer is the hosted service's address, which the form
	// starts with.
	DefaultServer string
	// StorageNote, when not "", says under the pane where the sign-in is
	// kept: unencrypted, on a device without a credential store.
	StorageNote string
}

// AccountState is the account as the screens show it. The token is never
// part of it.
type AccountState struct {
	SignedIn bool
	Email    string
	// Server is where the account lives as the summary names it (官方同步服务,
	// or the address); ServerURL the address, for signing in again.
	Server    string
	ServerURL string
	// Line is how syncing is going.
	Line SyncLine
	// Pending is how many changes aren't on the server yet.
	Pending int
	// AuthError: the server no longer takes the token; 重新登录 shows.
	AuthError bool
	// AttachmentQuota is the account's attachment usage line (e.g. "12 MB / 200 MB").
	AttachmentQuota string
}

// SyncLine is the one line saying how syncing goes (SyncLine.swift): its
// icon (Lucide), its words, whether it is a problem (red), and whether a
// sync is running (a spinner in place of the icon).
type SyncLine struct {
	Icon  string
	Text  string
	Error bool
	Busy  bool
}

// SignInRequest is what the form sends.
type SignInRequest struct {
	Email, Password, Server string
	Register                bool
}

// Problem is the message for a form that can't be sent yet, "" when it
// can.
func (r SignInRequest) Problem() string {
	if strings.TrimSpace(r.Email) == "" || r.Password == "" {
		return "请填写邮箱和密码"
	}
	return ""
}

// SubmitTitle is the submit button's: 登录, or 注册并登录.
func (r SignInRequest) SubmitTitle() string {
	if r.Register {
		return "注册并登录"
	}
	return "登录"
}

// The sign-out confirmation (SignOutConfirmation), worded by what would be
// lost.
const (
	signOutTitle  = "退出登录？"
	signOutAction = "退出"
)

// SignOutMessage is the confirmation's message.
func SignOutMessage(pending int) string {
	if pending == 0 {
		return "这台设备上的任务会被清除，重新登录后会从服务器同步回来。"
	}
	return "还有 " + strconv.Itoa(pending) + " 条改动没有同步到服务器，退出后会丢失。确定退出吗？"
}

// syncHint says when syncing happens.
const syncHint = "改动会在两秒后自动同步，之后每分钟、回到应用时也会同步。"

// MARK: - The form

// signInForm is the sign-in form's state, kept by what shows it.
type signInForm struct {
	a                       *AccountModel
	email, password, server *mui.Signal[string]
	// mode is the segment: 0 登录, 1 注册.
	mode *mui.Signal[int]
	// showPassword shows what the password field holds (passwordEye).
	showPassword *mui.Signal[bool]
	busy         *mui.Signal[bool]
	problem      *mui.Signal[string]
	serverOpen   *mui.Signal[bool]
}

// newSignInForm starts a form with the email and the server given ("" for
// none and the hosted service).
func newSignInForm(a *AccountModel, email, server string) *signInForm {
	if server == "" {
		server = a.DefaultServer
	}
	return &signInForm{
		a:            a,
		email:        mui.NewSignal(email),
		password:     mui.NewSignal(""),
		server:       mui.NewSignal(server),
		mode:         mui.NewSignal(0),
		showPassword: mui.NewSignal(false),
		busy:         mui.NewSignal(false),
		problem:      mui.NewSignal(""),
		serverOpen:   mui.NewSignal(false),
	}
}

func (f *signInForm) request() SignInRequest {
	return SignInRequest{Email: f.email.Peek(), Password: f.password.Peek(), Server: f.server.Peek(), Register: f.mode.Peek() == 1}
}

func (f *signInForm) register() bool { return f.mode.Get() == 1 }

// submit sends the form; then runs once signed in.
func (f *signInForm) submit(then func()) {
	if f.busy.Peek() {
		return
	}
	r := f.request()
	if p := r.Problem(); p != "" {
		f.problem.Set(p)
		return
	}
	f.busy.Set(true)
	f.problem.Set("")
	f.a.SignIn(r, func(problem string) {
		f.busy.Set(false)
		f.problem.Set(problem)
		if problem == "" {
			f.password.Set("")
			f.showPassword.Set(false)
			if then != nil {
				then()
			}
		}
	})
}

var (
	formInput = s.Of(s.Grow(1), s.MinWidth(0), s.Height(28), s.Padding(0, 8), s.Radius(6), s.Background(FieldFill),
		s.TextColor(TextPrimary), s.PlaceholderColor(TextSecondary))
	phoneInput = s.Of(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.TextColor(TextPrimary), s.PlaceholderColor(TextSecondary))
)

// signInFields are the form's fields (SignInFields): 登录 or 注册, the email
// and the password, what went wrong, and the server under 服务器. A desktop
// names each field beside it, a phone only in its prompt.
func signInFields(f *signInForm, m *Metrics, phone bool, onSubmit func()) {
	mui.Box().Style(s.Direction(s.Horizontal), s.Justify(s.Center), s.Margin(4, 0, 10, 0), s.NoShrink(true)).Children(func() {
		mui.Segmented(f.mode, "登录", "注册").Label("登录或注册").Disabled(f.busy)
	})
	var password mui.Element
	formCard(m, func() {
		formRow(m, func() {
			placeholder := "name@example.com"
			if phone {
				placeholder = "邮箱"
			} else {
				formLabel("邮箱", m)
			}
			submitOn(mui.TextInputBase(f.email).Placeholder(placeholder).
				Keyboard(mui.KeyboardEmail).Capitalize(mui.CapitalizeNone).Autocorrect(false).Autofill(mui.AutofillUsername).
				ReturnKey(mui.ReturnNext), func() { password.Focus() }).
				Label("邮箱").Disabled(f.busy).Style(fieldStyle(m, phone))
		})
		formSep(m)
		formRow(m, func() {
			placeholder := func() string {
				switch {
				case phone && f.register():
					return "密码（至少 8 位）"
				case phone:
					return "密码"
				case f.register():
					return "至少 8 位"
				}
				return "必填"
			}
			if !phone {
				formLabel("密码", m)
			}
			// The eye is inside the field's box, which stays as wide as the
			// one above it.
			mui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.When(phone, s.Height(s.Fill))).Children(func() {
				in := mui.TextInputBase(f.password).Password(func() bool { return !f.showPassword.Get() }).Placeholder(placeholder).
					Capitalize(mui.CapitalizeNone).Autocorrect(false).
					Autofill(mui.AutofillPassword).ReturnKey(mui.ReturnGo)
				submitOn(in, onSubmit).
					Label("密码").Disabled(f.busy).Style(fieldStyle(m, phone), s.PaddingRight(eyeWidth(phone))).Ref(&password)
				passwordEye(f, in, m, phone)
			})
		})
	})
	formFooter(m, func() {
		mui.Show(func() bool { return f.problem.Get() != "" }, func() {
			mui.Row().Style(s.Gap(5), s.Align(s.Start), s.NoShrink(true)).Role(mui.RoleAlert).
				Label(func() string { return "出错了：" + f.problem.Get() }).Children(func() {
				Icon("circle-alert", m.Sub+3, Overdue).Style(s.Margin(1, 0, 0, 0))
				mui.Text(f.problem).Style(s.FontSize(footerSize(m)), s.TextColor(Overdue), s.Grow(1), s.MinWidth(0))
			})
		})
		mui.Show(func() bool { return !f.register() }, func() {
			formNote("登录后，这台设备上已有的任务会合并进账号。", m)
		})
	})
	formCard(m, func() {
		mui.Collapsible("服务器", f.serverOpen, func() {
			formRow(m, func() {
				if !phone {
					formLabel("地址", m)
				}
				submitOn(mui.TextInputBase(f.server).Placeholder(f.a.DefaultServer).
					Keyboard(mui.KeyboardURL).Capitalize(mui.CapitalizeNone).Autocorrect(false), onSubmit).Label("服务器地址").Disabled(f.busy).Style(fieldStyle(m, phone))
			})
		}).Style(s.Padding(8, 0), s.FontSize(m.Body)).Disabled(f.busy)
	})
	formFooter(m, func() { formNote("默认是官方的同步服务；自己部署的服务器填它的地址。", m) })
}

// eyeWidth is the room passwordEye takes at the field's end: a finger's on
// a phone.
func eyeWidth(phone bool) float32 {
	if phone {
		return 44
	}
	return 30
}

// passwordEye shows what the password field in holds, or hides it again. It
// leaves the focus where it is, for typing to go on: a word the keyboard
// composes in the field is committed first (ime.go), the field's kind
// changing under it.
func passwordEye(f *signInForm, in *mui.TextInputElement, m *Metrics, phone bool) {
	title := func() string {
		if f.showPassword.Get() {
			return "隐藏密码"
		}
		return "显示密码"
	}
	b := mui.ButtonBase().Label(title).Disabled(f.busy).
		Style(plainButton, s.Position(s.Absolute), s.Right(0), s.Top(0), s.Bottom(0), s.Width(eyeWidth(phone)),
			s.Align(s.Center), s.Justify(s.Center), s.Disabled(s.Opacity(0.4)))
	if phone {
		// The icon ends where the card's rows do.
		b.Style(s.Justify(s.End))
	} else {
		b.Tooltip(title)
	}
	b.KeepFocus().OnClick(func() {
		endCompositionToType(in, f.password)
		f.showPassword.Set(!f.showPassword.Peek())
	}).Children(func() {
		mui.Show(f.showPassword, func() {
			Icon("eye-off", m.Body+3, TextSecondary)
		}, func() {
			Icon("eye", m.Body+3, TextSecondary)
		})
	})
}

func fieldStyle(m *Metrics, phone bool) s.Attr {
	if phone {
		return s.Of(phoneInput, s.FontSize(m.Body))
	}
	return s.Of(formInput, s.FontSize(m.Body))
}

// submitButton is 登录 / 注册并登录, a spinner while the request goes.
func submitButton(f *signInForm, onSubmit func()) mui.Element {
	title := func() string {
		if f.register() {
			return "注册并登录"
		}
		return "登录"
	}
	return mui.PrimaryButton("").Label(title).OnClick(onSubmit).Disabled(f.busy).Style(s.MinWidth(88), s.Justify(s.Center)).
		Children(func() {
			mui.Show(f.busy, func() {
				mui.Spinner().Label("正在登录").Style(s.Width(14), s.Height(14))
			}, func() {
				mui.Text(title).Style(s.NoWrap(true))
			})
		})
}

// MARK: - The pane

// AccountPane is 设置 › 账号 (AccountPane): the form while signed out, the
// account once in. h opens the confirmations and the sign-in sheet.
func AccountPane(a *AccountModel, m *Metrics, phone bool, h *settingsHost) {
	defer storageNote(a, m)
	mui.DynamicOn(func() bool { return a.State().SignedIn }, func(in bool) {
		if in {
			accountSummary(a, m, phone, h)
			return
		}
		f := newSignInForm(a, "", "")
		submit := func() { f.submit(nil) }
		signInFields(f, m, phone, submit)
		if phone {
			title := func() string {
				if f.register() {
					return "注册并登录"
				}
				return "登录"
			}
			formCard(m, func() {
				formButtonRow(m, "", submit, func() {
					mui.Show(f.busy, func() {
						mui.Spinner().Label("正在登录").Style(s.Width(18), s.Height(18))
					}, func() {
						mui.Text(title).Style(s.FontSize(m.Body), s.TextColor(Accent), s.FontWeight(s.Medium))
					})
				}).Label(title).Disabled(f.busy).Style(s.Justify(s.Center))
			})
			return
		}
		mui.Row().Style(s.Justify(s.End), s.Margin(12, 0, 0, 0), s.NoShrink(true)).Children(func() {
			submitButton(f, submit)
		})
	})
}

// storageNote says where the sign-in is kept, when that needs saying.
func storageNote(a *AccountModel, m *Metrics) {
	if a.StorageNote == "" {
		return
	}
	mui.Box().Style(s.Margin(14, 0, 0, 0), s.NoShrink(true)).Children(func() {
		formNote(a.StorageNote, m)
	})
}

// accountSummary is the signed-in account (AccountSummary): who, how
// syncing is going, what's waiting, 立即同步 and 退出登录.
func accountSummary(a *AccountModel, m *Metrics, phone bool, h *settingsHost) {
	st := mui.NewMemoFunc(a.State, func(x, y AccountState) bool { return x == y })
	formCard(m, func() {
		mui.Row().Style(s.Gap(12), s.Align(s.Center), s.Padding(10, 0), s.NoShrink(true)).Children(func() {
			avatar(true, 40)
			mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				mui.Text(func() string { return st.Get().Email }).
					Style(s.FontSize(m.Body+1), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.SingleLine(true))
				mui.Text(func() string { return st.Get().Server }).
					Style(s.FontSize(footerSize(m)), s.TextColor(TextSecondary), s.SingleLine(true))
			})
		})
	})
	formSpace(m)
	formCard(m, func() {
		formRow(m, func() {
			mui.Text("同步").Style(formTitle(m))
			mui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0), s.Shrink(1)).Children(func() {
				lineIcon(func() SyncLine { return st.Get().Line }, m.Body)
				mui.Text(func() string { return st.Get().Line.Text }).Style(s.FontSize(m.Body), s.TextAlign(s.End), s.MinWidth(0), s.Shrink(1),
					s.TextColor(func() s.Color {
						if st.Get().Line.Error {
							return Overdue
						}
						return TextSecondary
					}))
			})
		})
		formSep(m)
		formRow(m, func() {
			mui.Text("未同步的改动").Style(formTitle(m))
			mui.Text(func() string {
				if n := st.Get().Pending; n > 0 {
					return strconv.Itoa(n) + " 条"
				}
				return "没有"
			}).Style(s.FontSize(m.Body), s.TextColor(TextSecondary), s.NoWrap(true))
		})
		mui.Show(func() bool { return st.Get().AttachmentQuota != "" }, func() {
			formSep(m)
			formRow(m, func() {
				mui.Text("附件空间").Style(formTitle(m))
				mui.Text(func() string { return st.Get().AttachmentQuota }).
					Style(s.FontSize(m.Body), s.TextColor(TextSecondary), s.NoWrap(true))
			})
		})
		syncing := func() bool { return st.Get().Line.Busy }
		if phone {
			mui.Show(func() bool { return st.Get().AuthError }, func() {
				formSep(m)
				formButtonRow(m, "重新登录", func() { h.signInAgain.Set(true) }, nil)
			})
			formSep(m)
			formButtonRow(m, "立即同步", func() { a.SyncNow() }, nil).Disabled(syncing)
			return
		}
		formSep(m)
		mui.Row().Style(s.Gap(12), s.Align(s.Center), s.Padding(8, 0), s.NoShrink(true)).Children(func() {
			mui.Text(syncHint).Style(s.FontSize(m.Sub+1), s.TextColor(TextSecondary), s.Grow(1), s.MinWidth(0))
			mui.Show(func() bool { return st.Get().AuthError }, func() {
				mui.Button("重新登录…").OnClick(func() { h.signInAgain.Set(true) })
			})
			mui.Button("立即同步").OnClick(func() { a.SyncNow() }).Disabled(syncing)
		})
	})
	if phone {
		formFooter(m, func() { formNote(syncHint, m) })
		formCard(m, func() {
			formButtonRow(m, "退出登录", func() { h.askSignOut.Set(true) }, func() {
				mui.Text("退出登录").Style(s.FontSize(m.Body), s.TextColor(Overdue))
			}).Style(s.Justify(s.Center))
		})
		return
	}
	mui.Row().Style(s.Justify(s.End), s.Margin(12, 0, 0, 0), s.NoShrink(true)).Children(func() {
		mui.Button("退出登录…").OnClick(func() { h.askSignOut.Set(true) })
	})
}

// avatar is the account's picture: a white figure on the accent while
// signed in, a grey outline while not.
func avatar(signedIn bool, size float32) {
	if !signedIn {
		Icon("circle-user", size, TextSecondary)
		return
	}
	mui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Background(Accent), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip)).Children(func() {
		Icon("user", size*0.58, TextOnAccent)
	})
}

// lineIcon is a sync line's icon: a spinner while syncing, red for a
// problem.
func lineIcon(line func() SyncLine, size float32) {
	mui.Show(func() bool { return line().Busy }, func() {
		mui.Spinner().Label("正在同步").Style(s.Width(size+2), s.Height(size+2), s.NoShrink(true))
	}, func() {
		mui.Icon(func() *mui.SVG { return iconSVG(line().Icon) }).Style(s.Width(size+2), s.Height(size+2), s.NoShrink(true),
			s.TextColor(func() s.Color {
				if line().Error {
					return Overdue
				}
				return TextSecondary
			}))
	})
}

// MARK: - Signing in again

// signInSheet signs in in a dialog (SignInSheet), for 重新登录: the form
// with the account's email and server, then the first sync's progress; it
// closes once that is done.
func signInSheet(h *settingsHost, panel mui.Element) {
	a := h.m.Account
	m := Desktop
	if h.isPhone() {
		m = Phone
	}
	panel.Style(dialogPanel, s.Width(dialogWidth(440))).Label("登录账号")
	start := mui.Untrack(a.State)
	f := newSignInForm(a, start.Email, start.ServerURL)
	signedIn := mui.NewSignal(false)
	submit := func() { f.submit(func() { signedIn.Set(true) }) }
	// The first sync is done: nothing left to watch.
	mui.Watch(func() bool { return signedIn.Get() && !a.State().Line.Busy }, func(done, _ bool) {
		if done {
			h.signInAgain.Set(false)
		}
	})
	mui.Text(func() string {
		switch {
		case signedIn.Get():
			return "已登录"
		case f.register():
			return "注册账号"
		}
		return "登录账号"
	}).Style(dialogTitle).Role(mui.RoleHeading)
	mui.Column().Style(s.Padding(0, 16), s.Gap(0)).Children(func() {
		mui.Show(signedIn, func() {
			formCard(m, func() {
				formRow(m, func() {
					lineIcon(func() SyncLine { return a.State().Line }, m.Body)
					mui.Text(func() string { return a.State().Line.Text }).Style(formTitle(m))
				})
			})
			formFooter(m, func() { formNote("第一次同步会把这台设备上的任务和账号里的合在一起。", m) })
		}, func() {
			signInFields(f, m, false, submit)
		})
	})
	mui.Row().Style(dialogFoot).Children(func() {
		mui.Show(signedIn, func() {
			mui.PrimaryButton("完成").OnClick(func() { h.signInAgain.Set(false) })
		}, func() {
			mui.Button("取消").OnClick(func() { h.signInAgain.Set(false) }).Disabled(f.busy)
			submitButton(f, submit)
		})
	})
}
