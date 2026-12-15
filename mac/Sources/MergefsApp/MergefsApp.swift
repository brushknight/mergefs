import AppKit
import MergefsKit
import SwiftUI

/// The menu-bar app: the panel opens from the icon, the same panel can live in a window, and Settings.
@main
struct MergefsApp: App {
    @State private var panel = Panel(config: Config.load(tokens: KeychainToken()))

    var body: some Scene {
        MenuBarExtra {
            PanelView(panel: panel)
                .frame(width: 340)
        } label: {
            Image(systemName: panel.symbol)
                .task { await panel.follow() }
                .accessibilityLabel("mergefs")
        }
        .menuBarExtraStyle(.window)

        Window("mergefs", id: "main") {
            PanelView(panel: panel, lastCount: 10, inWindow: true)
                .frame(minWidth: 380, idealWidth: 420)
                .background(.regularMaterial)
        }
        .windowResizability(.contentSize)

        Settings {
            SettingsView(panel: panel)
        }
    }
}
