import SwiftUI

@main
struct MESHXClientApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var appDelegate
    @StateObject private var connectionManager = ConnectionManager.shared

    var body: some Scene {
        WindowGroup {
            ContentView()
                .environmentObject(connectionManager)
        }
        .windowStyle(.hiddenTitleBar)
        .windowResizability(.contentSize)

        MenuBarExtra {
            MenuBarView()
                .environmentObject(connectionManager)
        } label: {
            MenuBarIcon(isConnected: connectionManager.isConnected)
        }
        .menuBarExtraStyle(.window)

        Settings {
            SettingsView()
                .environmentObject(connectionManager)
        }
    }
}

/// Root content view that shows either onboarding or main view
struct ContentView: View {
    @EnvironmentObject var connectionManager: ConnectionManager

    var body: some View {
        Group {
            if !connectionManager.hasIdentity {
                // No identity - show onboarding
                OnboardingView()
            } else {
                // Identity exists - show main view (auto-unlocked for Version 2 keystores)
                MainView()
            }
        }
        .animation(.easeInOut(duration: 0.3), value: connectionManager.hasIdentity)
    }
}

class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        ConnectionManager.shared.startService()
    }

    func applicationWillTerminate(_ notification: Notification) {
        ConnectionManager.shared.stopService()
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        return false // Keep running in menu bar
    }
}

/// Menu bar icon - Simple mesh network icon
struct MenuBarIcon: View {
    let isConnected: Bool

    private var iconColor: Color {
        isConnected ? Color(hex: "00d4ff") : .gray
    }

    var body: some View {
        Image(systemName: "shield.checkered")
            .font(.system(size: 14))
            .foregroundColor(iconColor)
            .frame(width: 18, height: 18)
    }
}
