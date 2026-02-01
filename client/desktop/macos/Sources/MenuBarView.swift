import SwiftUI

struct MenuBarView: View {
    @EnvironmentObject var connectionManager: ConnectionManager

    var body: some View {
        VStack(spacing: 0) {
            // Status header
            HStack {
                Circle()
                    .fill(statusColor)
                    .frame(width: 10, height: 10)

                Text(connectionManager.state.rawValue)
                    .font(.system(size: 13, weight: .medium))

                Spacer()

                if connectionManager.isConnected {
                    Text(connectionManager.formatDuration())
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundColor(.secondary)
                }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .background(Color(nsColor: .windowBackgroundColor))

            Divider()

            // Connection info
            if connectionManager.isConnected {
                VStack(alignment: .leading, spacing: 8) {
                    let info = connectionManager.getCountryInfo(connectionManager.exitCountry)
                    infoRow(label: "Location", value: "\(info.flag) \(info.name)")
                    infoRow(label: "Region", value: connectionManager.exitRegion)
                    infoRow(label: "IP Address", value: connectionManager.exitIP)
                    infoRow(label: "Latency", value: "\(connectionManager.latencyMs) ms")

                    HStack(spacing: 16) {
                        HStack(spacing: 4) {
                            Image(systemName: "arrow.up")
                                .font(.system(size: 10))
                                .foregroundColor(.secondary)
                            Text(connectionManager.formatBytes(connectionManager.bytesUp))
                                .font(.system(size: 11, design: .monospaced))
                        }

                        HStack(spacing: 4) {
                            Image(systemName: "arrow.down")
                                .font(.system(size: 10))
                                .foregroundColor(.secondary)
                            Text(connectionManager.formatBytes(connectionManager.bytesDown))
                                .font(.system(size: 11, design: .monospaced))
                        }
                    }
                    .foregroundColor(.secondary)
                }
                .padding(16)

                Divider()
            }

            // Quick actions
            VStack(spacing: 4) {
                // Connect/Disconnect button
                Button(action: {
                    connectionManager.toggleConnection()
                }) {
                    HStack {
                        Image(systemName: connectionManager.isConnected ? "stop.fill" : "play.fill")
                            .frame(width: 20)

                        Text(connectionManager.isConnected ? "Disconnect" : "Connect")

                        Spacer()

                        if connectionManager.isConnecting {
                            ProgressView()
                                .scaleEffect(0.6)
                        }
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .background(Color.primary.opacity(0.05))
                .cornerRadius(6)
                .disabled(connectionManager.state == .connecting || connectionManager.state == .disconnecting || !connectionManager.isUnlocked)

                // Location menu
                Menu {
                    Button(action: {
                        connectionManager.selectedCountry = "Auto"
                    }) {
                        HStack {
                            Text("🌍 Automatic")
                            if connectionManager.selectedCountry == "Auto" {
                                Image(systemName: "checkmark")
                            }
                        }
                    }

                    Divider()

                    ForEach(Array(connectionManager.exitsByCountry.keys.sorted()), id: \.self) { country in
                        let info = connectionManager.getCountryInfo(country)
                        let count = connectionManager.exitsByCountry[country]?.count ?? 0
                        Button(action: {
                            connectionManager.selectedCountry = country
                        }) {
                            HStack {
                                Text("\(info.flag) \(info.name) (\(count))")
                                if country == connectionManager.selectedCountry {
                                    Image(systemName: "checkmark")
                                }
                            }
                        }
                    }
                } label: {
                    HStack {
                        Image(systemName: "location.fill")
                            .frame(width: 20)

                        let info = connectionManager.getCountryInfo(connectionManager.selectedCountry)
                        Text("Location: \(info.flag) \(info.name)")

                        Spacer()

                        Image(systemName: "chevron.right")
                            .font(.system(size: 10))
                            .foregroundColor(.secondary)
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(!connectionManager.isUnlocked)
            }
            .padding(8)

            Divider()

            // Bottom actions
            HStack {
                Button(action: {
                    NSApp.sendAction(Selector(("showSettingsWindow:")), to: nil, from: nil)
                }) {
                    Label("Settings", systemImage: "gear")
                }
                .buttonStyle(.plain)

                Spacer()

                Button(action: {
                    NSApplication.shared.terminate(nil)
                }) {
                    Label("Quit", systemImage: "power")
                }
                .buttonStyle(.plain)
            }
            .font(.system(size: 12))
            .foregroundColor(.secondary)
            .padding(.horizontal, 16)
            .padding(.vertical, 10)
        }
        .frame(width: 280)
    }

    private var statusColor: Color {
        switch connectionManager.state {
        case .connected:
            return .green
        case .connecting, .disconnecting:
            return .orange
        case .error:
            return .red
        case .disconnected:
            return .gray
        }
    }

    private func infoRow(label: String, value: String) -> some View {
        HStack {
            Text(label)
                .foregroundColor(.secondary)
            Spacer()
            Text(value)
                .font(.system(size: 12, design: .monospaced))
        }
        .font(.system(size: 12))
    }
}

#Preview {
    MenuBarView()
        .environmentObject(ConnectionManager.shared)
}
