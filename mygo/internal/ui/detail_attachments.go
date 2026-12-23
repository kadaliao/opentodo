package ui

// 附件 section of a task's detail (AttachmentsSection.swift): list, open,
// export, retry, delete, file picker button and desktop drag-and-drop.

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

func attachmentsSection(id string, get func() TaskDetail, trashed func() bool, model *Model, m *Metrics, phone bool) {
	hasActions := model.PickAttachments != nil || model.OpenAttachment != nil || model.DeleteAttachment != nil
	if !hasActions {
		// Demo models without attachment wiring still render if Attachments are populated.
		mui.Show(func() bool { return len(get().Attachments) > 0 }, func() {
			drawAttachmentsCard(id, get, trashed, model, m, phone)
		})
		return
	}
	mui.Show(func() bool { return !trashed() || len(get().Attachments) > 0 }, func() {
		drawAttachmentsCard(id, get, trashed, model, m, phone)
	})
}

func drawAttachmentsCard(id string, get func() TaskDetail, trashed func() bool, model *Model, m *Metrics, phone bool) {
	mui.Text(func() string {
		atts := get().Attachments
		if len(atts) == 0 {
			return "附件"
		}
		return "附件 " + strconv.Itoa(len(atts))
	}).Style(s.FontSize(m.Body), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.Margin(20, 10, -4, 10)).Role(mui.RoleHeading)

	box := mui.Column().Style(card, s.Padding(6, 10, 6, 10))
	if !phone && model.DropAttachments != nil {
		box.OnFileDrop(func(files []string) {
			if len(files) == 0 || mui.Untrack(trashed) {
				return
			}
			model.DropAttachments(id, files)
		})
	}
	box.Children(func() {
		mui.Show(func() bool { return get().AttachmentNotice != "" }, func() {
			mui.Row().Style(cardRow, s.Padding(6, 0), s.Gap(6)).Children(func() {
				Icon("triangle-alert", 14, TextSecondary)
				mui.Text(func() string { return get().AttachmentNotice }).
					Style(s.FontSize(m.Caption), s.TextColor(TextSecondary), s.Grow(1), s.MinWidth(0))
			})
			mui.Show(func() bool { return len(get().Attachments) > 0 || (!trashed() && model.PickAttachments != nil) }, func() {
				Hairline()
			})
		})

		mui.For(func() []AttachmentItem { return get().Attachments }, func(a AttachmentItem) string {
			return a.ID + "|" + a.Status + "|" + a.Error + "|" + strconv.FormatBool(a.Busy) + "|" + strconv.FormatBool(a.Local) + "|" + strconv.FormatBool(a.Uploaded)
		}, func(att AttachmentItem) {
			first := func() bool {
				atts := get().Attachments
				return len(atts) > 0 && atts[0].ID == att.ID
			}
			attachmentRow(id, att, m, phone, first, trashed, model)
		})

		mui.Show(func() bool { return !trashed() && model.PickAttachments != nil }, func() {
			mui.Show(func() bool { return len(get().Attachments) > 0 }, func() {
				Hairline().Style(s.Margin(4, 0, 0, 0))
			})
			atLimit := func() bool {
				t := get()
				limit := t.AttachmentLimit
				if limit <= 0 {
					limit = 20
				}
				return len(t.Attachments) >= limit
			}
			mui.Show(func() bool { return !atLimit() }, func() {
				mui.Row().Style(cardRow, s.Height(m.CardRow), s.Gap(8)).Children(func() {
					PlainButton("添加附件", func() {
						if model.PickAttachments != nil {
							model.PickAttachments(id)
						}
					}, func() {
						Icon("paperclip", 15, Accent)
						mui.Text("添加附件").Style(s.FontSize(m.Body), s.TextColor(Accent), s.NoWrap(true))
					})
					mui.Spacer()
					if !phone && model.DropAttachments != nil {
						mui.Show(func() bool { return len(get().Attachments) == 0 }, func() {
							mui.Text("可拖入文件").Style(s.FontSize(m.Caption), s.TextColor(TextTertiary), s.NoWrap(true))
						})
					}
				})
			}, func() {
				mui.Row().Style(cardRow, s.Height(m.CardRow-4)).Children(func() {
					mui.Text(func() string {
						limit := get().AttachmentLimit
						if limit <= 0 {
							limit = 20
						}
						return "已达单个任务附件上限（" + strconv.Itoa(limit) + " 个）"
					}).Style(s.FontSize(m.Caption), s.TextColor(TextSecondary))
				})
			})
		})
	})
}

func attachmentRow(taskID string, att AttachmentItem, m *Metrics, phone bool, first, readOnly func() bool, model *Model) {
	iconName := att.Icon
	if iconName == "" {
		iconName = "file-text"
	}
	row := mui.Column().Style(s.NoShrink(true)).Group()
	row.ContextMenu(func(menu *mui.Menu) {
		if model.OpenAttachment != nil {
			menu.Item("打开").OnClick(func() { model.OpenAttachment(taskID, att.ID) })
		}
		if model.ExportAttachment != nil {
			menu.Item("导出…").OnClick(func() { model.ExportAttachment(taskID, att.ID) })
		}
		if att.CanRetry && model.RetryAttachment != nil {
			menu.Item("重试上传").OnClick(func() { model.RetryAttachment(taskID, att.ID) })
		}
		if !mui.Untrack(readOnly) && model.DeleteAttachment != nil {
			menu.Separator()
			menu.Item("删除附件").OnClick(func() { model.DeleteAttachment(taskID, att.ID) })
		}
	})
	row.Children(func() {
		mui.Box().Style(s.Height(1), s.Margin(0, 0, 0, 38), s.Background(Separator), s.Invisible(first))
		mui.Row().Style(cardRow, s.Padding(6, 0), s.Gap(10)).Children(func() {
			// Main clickable area opens/downloads the attachment.
			openBtn := mui.ButtonBase().Label("附件 "+att.Filename).
				Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(0), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7))).
				OnClick(func() {
					if model.OpenAttachment != nil {
						model.OpenAttachment(taskID, att.ID)
					}
				})
			openBtn.Children(func() {
				mui.Box().Style(s.Width(28), s.Height(28), s.Radius(6), s.Background(AccentSoft), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
					Icon(iconName, 15, Accent)
				})
				mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
					mui.Text(att.Filename).Style(s.FontSize(m.Body), s.TextColor(TextPrimary), s.SingleLine(true))
					mui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
						mui.Text(att.Size).Style(s.FontSize(m.Caption), s.TextColor(TextSecondary), s.NoWrap(true))
						if att.Error != "" {
							mui.Text(att.Error).Style(s.FontSize(m.Caption), s.TextColor(Overdue), s.SingleLine(true))
						} else if att.Status != "" {
							mui.Text(att.Status).Style(s.FontSize(m.Caption), s.TextColor(TextSecondary), s.NoWrap(true))
						}
					})
				})
			})

			if att.Busy {
				mui.Spinner().Style(s.Width(14), s.Height(14), s.NoShrink(true))
			} else if att.CanRetry && model.RetryAttachment != nil {
				PlainButton("重试", func() { model.RetryAttachment(taskID, att.ID) }, func() {
					mui.Text("重试").Style(s.FontSize(m.Caption), s.TextColor(Accent), s.NoWrap(true))
				})
			} else if !att.Local && att.Uploaded {
				Icon("cloud", 14, TextSecondary)
			}

			if !phone {
				if model.ExportAttachment != nil {
					PlainButton("导出附件", func() { model.ExportAttachment(taskID, att.ID) }, func() {
						Icon("circle-arrow-up", 14, TextSecondary)
					}).Tooltip("导出附件").Style(s.Width(22), s.Height(22), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusWithin(s.Opacity(1)))
				}
				if model.DeleteAttachment != nil {
					mui.Show(func() bool { return !readOnly() }, func() {
						PlainButton("删除附件", func() { model.DeleteAttachment(taskID, att.ID) }, func() {
							Icon("x", 13, TextSecondary)
						}).Tooltip("删除附件").Style(s.Width(22), s.Height(22), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusWithin(s.Opacity(1)))
					})
				}
			}
		})
	})
}
