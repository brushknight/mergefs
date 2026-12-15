import AppKit
import MergefsKit
import SwiftUI

/// The panel: both storages, what is moving (with cancel), the last moves, Open folder and Open mergefs.
struct PanelView: View {
    @Bindable var panel: Panel
    var lastCount = 3
    var inWindow = false
    @Environment(\.openSettings) private var openSettings
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        VStack(spacing: 4) {
            header
            if let t = panel.shownTrouble { trouble(t) }
            storages
            if let m = panel.running { running(m) }
            let last = panel.last(lastCount)
            if !last.isEmpty { lastMoves(last) }
            footer
        }
        .padding(8)
        .font(.system(size: 13))
        .foregroundStyle(Theme.ink)
    }

    func settings() {
        NSApp.activate()
        openSettings()
    }

    var header: some View {
        HStack {
            Text("mergefs").font(.system(size: 13, weight: .semibold))
            Spacer()
            if !inWindow {
                Button {
                    NSApp.activate()
                    openWindow(id: "main")
                } label: {
                    Image(systemName: "macwindow")
                }
                .buttonStyle(.borderless)
                .help("Open in a window")
                .accessibilityLabel("Open in a window")
            }
            Button(action: settings) { Image(systemName: "slider.horizontal.3") }
                .buttonStyle(.borderless)
                .help("Settings")
                .accessibilityLabel("Settings")
        }
        .frame(height: 30)
        .padding(.horizontal, 8)
    }

    func trouble(_ t: Trouble) -> some View {
        Sheet {
            HStack(alignment: .center, spacing: 8) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(t.title).font(.system(size: 13, weight: .semibold)).foregroundStyle(Theme.warn)
                    Text(t.text).foregroundStyle(Theme.text2)
                }
                Spacer(minLength: 0)
                switch t {
                case .notSetUp, .wrongToken:
                    Button("Settings", action: settings).buttonStyle(PanelButtonStyle())
                case .notMoved(_, _, .some, _):
                    Button("Try again") { Task { await panel.retry() } }.buttonStyle(PanelButtonStyle())
                default:
                    EmptyView()
                }
            }
            .padding(12)
            if t == .notMounted {
                Text("docker restart mergefs-mount")
                    .font(.system(size: 12, design: .monospaced))
                    .textSelection(.enabled)
                    .padding(8)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Theme.quiet, in: RoundedRectangle(cornerRadius: 5))
                    .padding([.horizontal, .bottom], 12)
            }
        }
    }

    var lights: Color? {
        guard let m = panel.running, m.state == "running" else {
            return panel.background.running > 0 ? Theme.safe : nil
        }
        return m.to == .fast ? Theme.fast : Theme.safe
    }

    var storages: some View {
        Sheet {
            storage(name: "Fast SSD", drive: panel.fast, tint: Theme.fast) { SSDDrawing() }
            Divider().overlay(Theme.hair)
            storage(name: "Safe storage", drive: panel.safe, tint: Theme.safe) { NASDrawing(lights: lights) }
        }
    }

    func storage<D: View>(name: String, drive: Drive?, tint: Color, @ViewBuilder drawing: () -> D) -> some View {
        HStack(spacing: 14) {
            drawing().frame(width: 92, height: 36)
            VStack(alignment: .leading, spacing: 8) {
                HStack {
                    Text(name).font(.system(size: 14, weight: .semibold))
                    Spacer()
                    if let d = drive { Text("\(Format.size(d.free)) free").foregroundStyle(Theme.text2) }
                }
                Bar(share: drive.map { $0.total > 0 ? Double($0.used) / Double($0.total) : 0 } ?? 0, tint: tint)
            }
        }
        .padding(12)
        .accessibilityElement(children: .combine)
    }

    func running(_ m: Move) -> some View {
        Sheet {
            VStack(alignment: .leading, spacing: 8) {
                HStack(spacing: 6) {
                    (Text(m.title).fontWeight(.semibold) + Text(m.to == .fast ? " to fast" : " to safe"))
                        .lineLimit(1).truncationMode(.middle)
                    Spacer()
                    Text(panel.progress).monospacedDigit()
                    Button { Task { await panel.cancel() } } label: { Image(systemName: "xmark") }
                        .buttonStyle(.borderless)
                        .help("Cancel")
                        .accessibilityLabel("Cancel \(m.title)")
                }
                Bar(share: m.percent / 100, tint: m.to == .fast ? Theme.fast : Theme.safe)
                if panel.waiting > 0 {
                    Text("\(panel.waiting) waiting").foregroundStyle(Theme.text2)
                }
            }
            .padding(12)
        }
    }

    func lastMoves(_ last: [LastMove]) -> some View {
        Sheet {
            VStack(spacing: 10) {
                ForEach(last) { l in
                    HStack {
                        VStack(alignment: .leading, spacing: 1) {
                            Text(l.title).font(.system(size: 13, weight: .semibold)).lineLimit(1).truncationMode(.middle)
                            Text(l.detail).foregroundStyle(Theme.text2)
                        }
                        Spacer()
                        if let back = l.back {
                            Button(back == .fast ? "To fast" : "To safe") { Task { await panel.again(l) } }
                                .buttonStyle(PanelButtonStyle())
                                .accessibilityLabel("\(l.title) \(back == .fast ? "to fast" : "to safe")")
                        }
                    }
                }
            }
            .padding(12)
        }
    }

    var footer: some View {
        Sheet {
            HStack(spacing: 8) {
                Spacer()
                Button("Open folder", action: openFolder).buttonStyle(PanelButtonStyle())
                Button("Open mergefs") {
                    if let u = panel.config.client.server { NSWorkspace.shared.open(u) } else { settings() }
                }
                .buttonStyle(PanelButtonStyle(main: true))
            }
            .padding(8)
        }
    }

    /// The merged folder where it is mounted on this Mac; else its SMB address, which Finder mounts.
    func openFolder() {
        let local = panel.config.mountPath
        if !local.isEmpty, FileManager.default.fileExists(atPath: local) {
            NSWorkspace.shared.open(URL(fileURLWithPath: local))
        } else if let smb = panel.server?.mergedFolder.smbAddress, let u = URL(string: smb), !smb.isEmpty {
            NSWorkspace.shared.open(u)
        } else {
            settings()
        }
    }
}
