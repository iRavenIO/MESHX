import SwiftUI

struct SettingsView: View {
    @EnvironmentObject var connectionManager: ConnectionManager
    @AppStorage("launchAtLogin") private var launchAtLogin = false

    var body: some View {
        TabView {
            GeneralSettingsView(
                autoConnect: $connectionManager.autoConnect,
                launchAtLogin: $launchAtLogin
            )
            .tabItem {
                Label("General", systemImage: "gear")
            }

            SecuritySettingsView(
                killSwitchEnabled: $connectionManager.killSwitchEnabled
            )
            .tabItem {
                Label("Security", systemImage: "lock.shield")
            }

            AboutView()
            .tabItem {
                Label("About", systemImage: "info.circle")
            }
        }
        .frame(width: 450, height: 300)
    }
}

struct GeneralSettingsView: View {
    @Binding var autoConnect: Bool
    @Binding var launchAtLogin: Bool

    var body: some View {
        Form {
            Section {
                Toggle("Connect automatically on launch", isOn: $autoConnect)

                Toggle("Launch at login", isOn: $launchAtLogin)
            } header: {
                Text("Startup")
            }

            Section {
                LabeledContent("Data Location") {
                    Text("~/Library/Application Support/MESHX")
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundColor(.secondary)
                }

                Button("Open Data Folder") {
                    let url = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!.appendingPathComponent("MESHX")
                    NSWorkspace.shared.open(url)
                }
            } header: {
                Text("Data")
            }
        }
        .formStyle(.grouped)
        .padding()
    }
}

struct SecuritySettingsView: View {
    @Binding var killSwitchEnabled: Bool

    var body: some View {
        Form {
            Section {
                Toggle(isOn: $killSwitchEnabled) {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Kill Switch")
                        Text("Block all internet traffic if VPN disconnects unexpectedly")
                            .font(.caption)
                            .foregroundColor(.secondary)
                    }
                }
            } header: {
                Text("Network Protection")
            }

            Section {
                VStack(alignment: .leading, spacing: 8) {
                    Label("End-to-end encrypted", systemImage: "lock.fill")
                    Label("No logging policy", systemImage: "eye.slash.fill")
                    Label("Open source", systemImage: "chevron.left.forwardslash.chevron.right")
                }
                .font(.system(size: 13))
                .foregroundColor(.secondary)
            } header: {
                Text("Privacy")
            }
        }
        .formStyle(.grouped)
        .padding()
    }
}

struct AboutView: View {
    var body: some View {
        VStack(spacing: 20) {
            Image(systemName: "shield.checkered")
                .font(.system(size: 48))
                .foregroundStyle(
                    LinearGradient(
                        colors: [Color(hex: "00d4ff"), Color(hex: "7c3aed")],
                        startPoint: .leading,
                        endPoint: .trailing
                    )
                )

            Text("MESHX")
                .font(.system(size: 24, weight: .bold, design: .rounded))

            Text("Version 0.1.0")
                .font(.system(size: 13))
                .foregroundColor(.secondary)

            Text("Secure, decentralized VPN mesh network")
                .font(.system(size: 13))
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)

            Spacer()

            HStack(spacing: 20) {
                Link("Website", destination: URL(string: "https://meshx.network")!)
                Link("GitHub", destination: URL(string: "https://github.com/iRavenIO/MESHX")!)
            }
            .font(.system(size: 12))
        }
        .padding(30)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

#Preview {
    SettingsView()
        .environmentObject(ConnectionManager.shared)
}
