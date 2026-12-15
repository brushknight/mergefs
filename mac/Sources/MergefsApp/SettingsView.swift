import AppKit
import MergefsKit
import SwiftUI

/// The server's address and token (kept in the Keychain), and where the merged folder is mounted on this Mac.
struct SettingsView: View {
    @Bindable var panel: Panel
    @State private var server = ""
    @State private var token = ""
    @State private var mount = ""
    @State private var status: String?
    @State private var bad = false
    @State private var busy = false

    var body: some View {
        Form {
            Section("Server") {
                TextField("Address", text: $server, prompt: Text("http://server:8080"))
                SecureField("Token", text: $token)
                Text("From .env, or docker logs mergefs").font(.caption).foregroundStyle(.secondary)
            }
            Section("Merged folder on this Mac") {
                HStack {
                    TextField("Mounted at", text: $mount, prompt: Text("/Volumes/media"))
                    Button("Choose") { choose() }
                }
                Text("Open folder opens it here. Left empty, it opens the server's SMB address.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            HStack {
                if let status {
                    Text(status).foregroundStyle(bad ? Theme.warn : Theme.text2)
                }
                Spacer()
                Button("Save") { Task { await save() } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(busy)
            }
        }
        .formStyle(.grouped)
        .frame(width: 460)
        .onAppear {
            server = panel.config.server
            token = panel.config.token
            mount = panel.config.mountPath
        }
    }

    func choose() {
        let p = NSOpenPanel()
        p.canChooseDirectories = true
        p.canChooseFiles = false
        p.allowsMultipleSelection = false
        if p.runModal() == .OK, let u = p.url { mount = u.path }
    }

    /// Checks the address and token before keeping them.
    func save() async {
        busy = true
        defer { busy = false }
        let c = Config(server: server.trimmingCharacters(in: .whitespaces), mountPath: mount,
                       token: token.trimmingCharacters(in: .whitespacesAndNewlines))
        guard Client.address(c.server) != nil else {
            (status, bad) = ("That address does not look right", true)
            return
        }
        do {
            _ = try await c.client.drives()
            (status, bad) = ("Connected", false)
        } catch ClientError.unauthorized {
            (status, bad) = ("That token did not work", true)
            return
        } catch {
            (status, bad) = ("No answer from mergefs", true)
            return
        }
        c.save(tokens: KeychainToken())
        panel.applied(c)
        await panel.refresh()
    }
}
