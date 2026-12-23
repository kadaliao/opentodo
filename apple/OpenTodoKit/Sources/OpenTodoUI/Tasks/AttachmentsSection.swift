// 附件 section of a task's detail (TaskDetailView.swift): pick files, pick
// photos, Quick Look preview, export, delete, retry failed uploads, and
// drag-and-drop files onto the section on macOS.
//
// Files are stored locally right away (works offline); background upload and
// on-demand download run through `AppModel.attachmentsTransfer`.

import OpenTodoData
import OpenTodoDomain
import PhotosUI
import QuickLook
import SwiftUI
import UniformTypeIdentifiers
#if os(macOS)
import AppKit
#else
import UIKit
#endif

struct AttachmentsSection: View {
    @Environment(AppModel.self) private var model
    @Environment(\.uiScale) private var s
    var taskId: String
    var readOnly: Bool

    @State private var importingFiles = false
    @State private var pickedPhotos: [PhotosPickerItem] = []
    @State private var previewURL: URL?
    @State private var exportItem: ExportState?
    @State private var dropTargeted = false

    private struct ExportState {
        var document: AttachmentExportDocument
        var contentType: UTType
        var filename: String
    }

    private var transfer: AttachmentTransfer? { model.attachmentsTransfer }
    private var limit: Int { transfer?.capability.status?.maxPerTask ?? maxAttachmentsPerTask }
    private var signedIn: Bool { model.services?.sync.account != nil }

    var body: some View {
        let items = model.attachments(of: taskId)
        if !readOnly || !items.isEmpty {
            Section {
                if let banner = serverBanner(hasPending: items.contains { !$0.uploaded }) {
                    Label(banner, systemImage: "exclamationmark.triangle")
                        .uiFont(.caption)
                        .foregroundStyle(.secondary)
                }
                #if os(macOS)
                ForEach(items) { att in
                    row(att)
                }
                #else
                ForEach(items) { att in
                    row(att)
                }
                .onDelete(perform: readOnly ? nil : { offsets in
                    for i in offsets {
                        let att = items[i]
                        Task { await model.deleteAttachment(att) }
                    }
                })
                #endif
                if !readOnly {
                    addRow(count: items.count)
                }
            } header: {
                HStack {
                    if items.isEmpty {
                        Text("附件")
                    } else {
                        Text(verbatim: "附件 \(items.count)")
                    }
                    #if os(macOS)
                    if dropTargeted && !readOnly {
                        Spacer()
                        Text("松开以添加附件")
                            .uiFont(.caption)
                            .foregroundStyle(.tint)
                    }
                    #endif
                }
                .uiDefaultFont(.headline)
            }
            #if os(macOS)
            .onDrop(of: [.fileURL], isTargeted: $dropTargeted, perform: handleDrop)
            #endif
            .fileImporter(
                isPresented: $importingFiles,
                allowedContentTypes: [.item],
                allowsMultipleSelection: true
            ) { result in
                switch result {
                case .success(let urls):
                    Task {
                        for url in urls {
                            await model.addAttachmentFile(to: taskId, from: url)
                        }
                    }
                case .failure(let error):
                    model.notices.show("选择文件失败：\(error.localizedDescription)")
                }
            }
            .onChange(of: pickedPhotos) { _, items in
                guard !items.isEmpty else { return }
                pickedPhotos = []
                Task { await importPickedPhotos(items) }
            }
            .quickLookPreview($previewURL)
            .fileExporter(
                isPresented: Binding(get: { exportItem != nil }, set: { if !$0 { exportItem = nil } }),
                document: exportItem?.document,
                contentType: exportItem?.contentType ?? .data,
                defaultFilename: exportItem?.filename
            ) { result in
                if case .failure(let error) = result {
                    model.notices.show("导出失败：\(error.localizedDescription)")
                }
            }
        }
    }

    // MARK: - Subviews

    private func row(_ att: TaskAttachment) -> some View {
        AttachmentRow(
            attachment: att,
            localURL: model.isAttachmentLocal(att) ? model.attachmentStore.blobURL(sha256: att.sha256) : nil,
            isUploading: transfer?.uploading.contains(att.id) == true,
            isDownloading: transfer?.downloading.contains(att.id) == true,
            uploadError: transfer?.uploadErrors[att.id],
            downloadError: transfer?.downloadErrors[att.id],
            signedIn: signedIn,
            readOnly: readOnly,
            onPreview: { Task { await openPreview(att) } },
            onOpenExternal: { Task { await openWithDefaultApp(att) } },
            onExport: { Task { await startExport(att) } },
            onRetry: { model.retryAttachmentUpload(att) },
            onDelete: { Task { await model.deleteAttachment(att) } }
        )
    }

    @ViewBuilder
    private func addRow(count: Int) -> some View {
        let remaining = limit - count
        let scale = s
        if remaining > 0 {
            HStack(spacing: 12 * scale) {
                Button {
                    importingFiles = true
                } label: {
                    HStack(spacing: 5 * scale) {
                        Image(systemName: "paperclip")
                        Text("添加文件")
                    }
                    .foregroundStyle(.tint)
                }
                .buttonStyle(.borderless)
                PhotosPicker(
                    selection: $pickedPhotos,
                    maxSelectionCount: max(1, remaining),
                    matching: .any(of: [.images, .videos])
                ) {
                    HStack(spacing: 5 * scale) {
                        Image(systemName: "photo")
                        Text("照片")
                    }
                    .foregroundStyle(.tint)
                }
                .buttonStyle(.borderless)
                Spacer(minLength: 0)
                #if os(macOS)
                if count == 0 {
                    Text("可拖入文件")
                        .uiFont(.caption)
                        .foregroundStyle(.tertiary)
                }
                #endif
            }
        } else {
            Text(verbatim: "已达单个任务附件上限（\(limit) 个）")
                .uiFont(.caption)
                .foregroundStyle(.secondary)
        }
    }

    private func serverBanner(hasPending: Bool) -> String? {
        guard signedIn, let cap = transfer?.capability else { return nil }
        switch cap {
        case .unsupported:
            return "当前同步服务版本较旧，不支持同步附件，请升级服务端。"
        case .disabled:
            return hasPending ? "服务器未开启附件功能，附件仅保存在本机。" : nil
        case .unknown, .available:
            return nil
        }
    }

    // MARK: - Actions

    private func openPreview(_ att: TaskAttachment) async {
        guard let url = await model.prepareAttachmentFile(att) else { return }
        previewURL = url
    }

    private func openWithDefaultApp(_ att: TaskAttachment) async {
        guard let url = await model.prepareAttachmentFile(att) else { return }
        #if os(macOS)
        NSWorkspace.shared.open(url)
        #else
        previewURL = url
        #endif
    }

    private func startExport(_ att: TaskAttachment) async {
        guard let url = await model.prepareAttachmentFile(att) else { return }
        let ext = (att.filename as NSString).pathExtension
        let utType = UTType(filenameExtension: ext) ?? .data
        exportItem = ExportState(
            document: AttachmentExportDocument(url: url),
            contentType: utType,
            filename: sanitizeAttachmentFilename(att.filename)
        )
    }

    private func importPickedPhotos(_ items: [PhotosPickerItem]) async {
        let stamp = Int(Date().timeIntervalSince1970)
        for (idx, item) in items.enumerated() {
            do {
                guard let data = try await item.loadTransferable(type: Data.self) else { continue }
                let type = item.supportedContentTypes.first
                let ext = type?.preferredFilenameExtension ?? "jpg"
                let mime = type?.preferredMIMEType ?? mimeTypeForFilename("file.\(ext)")
                let suffix = items.count > 1 ? "_\(idx + 1)" : ""
                let filename = "照片_\(stamp)\(suffix).\(ext)"
                await model.addAttachmentData(to: taskId, data: data, filename: filename, mimeType: mime)
            } catch {
                model.notices.show("读取照片失败：\(error.localizedDescription)")
            }
        }
    }

    #if os(macOS)
    private func handleDrop(_ providers: [NSItemProvider]) -> Bool {
        guard !readOnly else { return false }
        let fileProviders = providers.filter { $0.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier) }
        guard !fileProviders.isEmpty else { return false }
        for provider in fileProviders {
            _ = provider.loadObject(ofClass: URL.self) { url, _ in
                guard let url else { return }
                Task { @MainActor in
                    await model.addAttachmentFile(to: taskId, from: url)
                }
            }
        }
        return true
    }
    #endif
}

// MARK: - Row

private struct AttachmentRow: View {
    @Environment(\.uiScale) private var s
    let attachment: TaskAttachment
    let localURL: URL?
    let isUploading: Bool
    let isDownloading: Bool
    let uploadError: String?
    let downloadError: String?
    let signedIn: Bool
    let readOnly: Bool
    let onPreview: () -> Void
    let onOpenExternal: () -> Void
    let onExport: () -> Void
    let onRetry: () -> Void
    let onDelete: () -> Void

    @State private var hovering = false

    var body: some View {
        HStack(spacing: 10 * s) {
            Button(action: onPreview) {
                HStack(spacing: 10 * s) {
                    thumbnail
                    VStack(alignment: .leading, spacing: 2 * s) {
                        Text(attachment.filename)
                            .uiFont(.body)
                            .foregroundStyle(.primary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                        subtitle
                    }
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if isUploading || isDownloading {
                ProgressView()
                    .controlSize(.small)
            } else if uploadError != nil {
                Button("重试", action: onRetry)
                    .uiFont(.caption)
                    .buttonStyle(.borderless)
                    .foregroundStyle(.tint)
            } else if downloadError != nil {
                Button("重试", action: onPreview)
                    .uiFont(.caption)
                    .buttonStyle(.borderless)
                    .foregroundStyle(.tint)
            } else if localURL == nil && attachment.uploaded {
                Image(systemName: "icloud.and.arrow.down")
                    .uiFont(.callout)
                    .foregroundStyle(.secondary)
                    .accessibilityLabel("未下载")
            }

            #if os(macOS)
            HStack(spacing: 6 * s) {
                Button("导出", systemImage: "square.and.arrow.up", action: onExport)
                    .labelStyle(.iconOnly)
                    .buttonStyle(.borderless)
                    .foregroundStyle(.secondary)
                    .help("导出附件")
                if !readOnly {
                    Button("删除附件", systemImage: "xmark", action: onDelete)
                        .labelStyle(.iconOnly)
                        .buttonStyle(.borderless)
                        .foregroundStyle(.secondary)
                        .help("删除附件")
                }
            }
            .opacity(hovering ? 1 : 0)
            #endif
        }
        .onHover { hovering = $0 }
        .contextMenu {
            Button("预览", systemImage: "eye", action: onPreview)
            #if os(macOS)
            Button("用默认应用打开", systemImage: "arrow.up.forward.app", action: onOpenExternal)
            #endif
            Button("导出…", systemImage: "square.and.arrow.up", action: onExport)
            if uploadError != nil {
                Button("重试上传", systemImage: "arrow.clockwise", action: onRetry)
            }
            if !readOnly {
                Divider()
                Button("删除附件", systemImage: "trash", role: .destructive, action: onDelete)
            }
        }
    }

    @ViewBuilder
    private var thumbnail: some View {
        let box = 30 * s
        if let localURL, isImageAttachment(mimeType: attachment.mimeType, filename: attachment.filename),
           let image = loadThumbnailImage(at: localURL) {
            image
                .resizable()
                .scaledToFill()
                .frame(width: box, height: box)
                .background(.tint.opacity(0.12))
                .clipShape(RoundedRectangle(cornerRadius: 6 * s, style: .continuous))
        } else {
            Image(systemName: iconSymbol)
                .uiFont(.callout)
                .foregroundStyle(.tint)
                .frame(width: box, height: box)
                .background(.tint.opacity(0.12), in: RoundedRectangle(cornerRadius: 6 * s, style: .continuous))
        }
    }

    @ViewBuilder
    private var subtitle: some View {
        HStack(spacing: 6 * s) {
            Text(formatFileSize(attachment.size))
                .foregroundStyle(.secondary)
                .monospacedDigit()
            if isUploading {
                Text("上传中…").foregroundStyle(.secondary)
            } else if isDownloading {
                Text("下载中…").foregroundStyle(.secondary)
            } else if let err = uploadError {
                Text(err).foregroundStyle(.red).lineLimit(1)
            } else if let err = downloadError {
                Text(err).foregroundStyle(.red).lineLimit(1)
            } else if !attachment.uploaded {
                Text(signedIn ? "待上传" : "仅本机").foregroundStyle(.secondary)
            } else if localURL == nil {
                Text("轻点下载").foregroundStyle(.secondary)
            }
        }
        .uiFont(.caption)
    }

    private var iconSymbol: String {
        switch attachmentKind(mimeType: attachment.mimeType, filename: attachment.filename) {
        case .image: "photo"
        case .pdf: "doc.richtext"
        case .document: "doc.text"
        case .spreadsheet: "tablecells"
        case .presentation: "play.rectangle"
        case .archive: "doc.zipper"
        case .audio: "waveform"
        case .video: "film"
        case .other: "doc"
        }
    }
}

private func loadThumbnailImage(at url: URL) -> Image? {
    #if os(macOS)
    guard let img = NSImage(contentsOf: url) else { return nil }
    return Image(nsImage: img)
    #else
    guard let img = UIImage(contentsOfFile: url.path) else { return nil }
    return Image(uiImage: img)
    #endif
}

// MARK: - FileDocument for .fileExporter

private struct AttachmentExportDocument: FileDocument {
    static let readableContentTypes: [UTType] = [.item]
    let url: URL

    init(url: URL) { self.url = url }

    init(configuration: ReadConfiguration) throws {
        throw CocoaError(.fileReadUnsupportedScheme)
    }

    func fileWrapper(configuration: WriteConfiguration) throws -> FileWrapper {
        try FileWrapper(url: url, options: [])
    }
}
