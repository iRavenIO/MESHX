import SwiftUI
import UniformTypeIdentifiers

struct SettingsView: View {
    @EnvironmentObject var connectionManager: ConnectionManager
    @AppStorage("launchAtLogin") private var launchAtLogin = false

    var body: some View {
        TabView {
            IdentitySettingsView()
                .environmentObject(connectionManager)
                .tabItem {
                    Label("Identity", systemImage: "person.crop.circle")
                }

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
        .frame(width: 500, height: 400)
    }
}

// MARK: - Identity Settings
struct IdentitySettingsView: View {
    @EnvironmentObject var connectionManager: ConnectionManager
    @State private var showFilePicker = false
    @State private var showDeleteConfirm = false
    @State private var isImporting = false
    @State private var importError: String = ""
    @State private var selectedIdentityIndex: Int = 0

    var body: some View {
        Form {
            // Current Identity Section
            Section {
                if connectionManager.hasIdentity {
                    VStack(alignment: .leading, spacing: 12) {
                        // Active identity indicator
                        HStack {
                            Circle()
                                .fill(Color.green)
                                .frame(width: 8, height: 8)
                            Text("Active Identity")
                                .font(.system(size: 11, weight: .medium))
                                .foregroundColor(.green)
                        }

                        // Node ID
                        LabeledContent("Node ID") {
                            Text(connectionManager.nodeID)
                                .font(.system(size: 11, design: .monospaced))
                                .foregroundColor(.secondary)
                                .textSelection(.enabled)
                        }

                        // Seeds
                        if !connectionManager.seeds.isEmpty {
                            LabeledContent("Relay Seeds") {
                                VStack(alignment: .trailing, spacing: 2) {
                                    ForEach(connectionManager.seeds.prefix(3), id: \.self) { seed in
                                        Text(seed)
                                            .font(.system(size: 10, design: .monospaced))
                                            .foregroundColor(.secondary)
                                    }
                                    if connectionManager.seeds.count > 3 {
                                        Text("+\(connectionManager.seeds.count - 3) more")
                                            .font(.system(size: 10))
                                            .foregroundColor(.secondary)
                                    }
                                }
                            }
                        }
                    }
                } else {
                    HStack {
                        Image(systemName: "exclamationmark.triangle")
                            .foregroundColor(.orange)
                        Text("No identity configured")
                            .foregroundColor(.secondary)
                    }
                }
            } header: {
                Text("Current Identity")
            }

            // Identity Actions
            Section {
                HStack(spacing: 12) {
                    Button(action: { showFilePicker = true }) {
                        HStack {
                            Image(systemName: "plus.circle.fill")
                            Text(connectionManager.hasIdentity ? "Import New Bundle" : "Import Bundle")
                        }
                    }
                    .disabled(isImporting)

                    if connectionManager.hasIdentity {
                        Button(role: .destructive, action: { showDeleteConfirm = true }) {
                            HStack {
                                Image(systemName: "trash")
                                Text("Delete Identity")
                            }
                        }
                        .disabled(connectionManager.isConnected)
                    }
                }

                if isImporting {
                    HStack {
                        ProgressView()
                            .scaleEffect(0.7)
                        Text("Importing...")
                            .font(.system(size: 12))
                            .foregroundColor(.secondary)
                    }
                }

                if !importError.isEmpty {
                    Text(importError)
                        .font(.system(size: 12))
                        .foregroundColor(.red)
                }
            } header: {
                Text("Actions")
            }

            // Saved Identities Section (for future multi-identity support)
            Section {
                if connectionManager.savedIdentities.isEmpty {
                    Text("No saved identities")
                        .foregroundColor(.secondary)
                        .font(.system(size: 12))
                } else {
                    ForEach(Array(connectionManager.savedIdentities.enumerated()), id: \.element.nodeID) { index, identity in
                        HStack {
                            VStack(alignment: .leading, spacing: 2) {
                                HStack {
                                    Text(identity.name)
                                        .font(.system(size: 13, weight: .medium))
                                    if identity.nodeID == connectionManager.nodeID {
                                        Text("Active")
                                            .font(.system(size: 9, weight: .medium))
                                            .foregroundColor(.white)
                                            .padding(.horizontal, 6)
                                            .padding(.vertical, 2)
                                            .background(Color.green)
                                            .cornerRadius(4)
                                    }
                                }
                                Text(identity.nodeID.prefix(20) + "...")
                                    .font(.system(size: 10, design: .monospaced))
                                    .foregroundColor(.secondary)
                            }

                            Spacer()

                            if identity.nodeID != connectionManager.nodeID {
                                Button("Switch") {
                                    Task {
                                        await connectionManager.switchIdentity(to: identity.nodeID)
                                    }
                                }
                                .font(.system(size: 11))
                                .disabled(connectionManager.isConnected)
                            }
                        }
                        .padding(.vertical, 4)
                    }
                }
            } header: {
                Text("Saved Identities")
            } footer: {
                Text("You can save multiple identities and switch between them when disconnected.")
                    .font(.system(size: 10))
            }
        }
        .formStyle(.grouped)
        .fileImporter(
            isPresented: $showFilePicker,
            allowedContentTypes: [UTType.json],
            allowsMultipleSelection: false
        ) { result in
            switch result {
            case .success(let files):
                if let file = files.first {
                    importBundle(from: file.path)
                }
            case .failure(let error):
                importError = error.localizedDescription
            }
        }
        .alert("Delete Identity?", isPresented: $showDeleteConfirm) {
            Button("Cancel", role: .cancel) { }
            Button("Delete", role: .destructive) {
                try? connectionManager.deleteIdentity()
            }
        } message: {
            Text("This will remove your MESHX identity from this device. You'll need to import a new enrollment bundle to connect again.")
        }
    }

    private func importBundle(from path: String) {
        importError = ""
        isImporting = true

        Task {
            do {
                try await connectionManager.importBundle(bundlePath: path)
                await MainActor.run {
                    isImporting = false
                }
            } catch {
                await MainActor.run {
                    importError = error.localizedDescription
                    isImporting = false
                }
            }
        }
    }
}

// MARK: - General Settings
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
    }
}

// MARK: - Security Settings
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
    }
}

// MARK: - About View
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
