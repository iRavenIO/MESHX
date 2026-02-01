import SwiftUI

struct MainView: View {
    @EnvironmentObject var connectionManager: ConnectionManager
    @State private var isHovering = false

    var body: some View {
        VStack(spacing: 0) {
            // Header
            headerView

            // Main content
            ScrollView {
                VStack(spacing: 24) {
                    // Connection status circle
                    connectionStatusView

                    // Connect button
                    connectButton

                    // Stats (when connected)
                    if connectionManager.isConnected {
                        statsView
                    }

                    // Location selector with dynamic exits
                    locationSelector
                }
                .padding(32)
            }
        }
        .frame(width: 400, height: connectionManager.isConnected ? 580 : 500)
        .background(
            LinearGradient(
                colors: [Color(hex: "1a1a2e"), Color(hex: "16213e")],
                startPoint: .top,
                endPoint: .bottom
            )
        )
    }

    // MARK: - Header
    private var headerView: some View {
        HStack {
            MESHXLogo(size: 32)

            Text("MESHX")
                .font(.system(size: 20, weight: .bold, design: .rounded))
                .foregroundColor(.white)

            Spacer()

            // Node ID badge
            if !connectionManager.nodeID.isEmpty {
                Text(connectionManager.nodeID.prefix(12) + "...")
                    .font(.system(size: 10, design: .monospaced))
                    .foregroundColor(.white.opacity(0.5))
                    .padding(.horizontal, 8)
                    .padding(.vertical, 4)
                    .background(Color.white.opacity(0.05))
                    .cornerRadius(4)
            }

            Button(action: {
                NSApp.sendAction(Selector(("showSettingsWindow:")), to: nil, from: nil)
            }) {
                Image(systemName: "gear")
                    .font(.system(size: 16))
                    .foregroundColor(.white.opacity(0.7))
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 24)
        .padding(.vertical, 16)
        .background(Color.white.opacity(0.05))
    }

    // MARK: - Connection Status
    private var connectionStatusView: some View {
        ZStack {
            // Outer glow
            Circle()
                .fill(statusColor.opacity(0.2))
                .frame(width: 160, height: 160)
                .blur(radius: 20)

            // Main circle
            Circle()
                .stroke(
                    LinearGradient(
                        colors: connectionManager.isConnected
                            ? [Color(hex: "00d4ff"), Color(hex: "00ff88")]
                            : [Color.gray.opacity(0.5), Color.gray.opacity(0.3)],
                        startPoint: .topLeading,
                        endPoint: .bottomTrailing
                    ),
                    lineWidth: 4
                )
                .frame(width: 140, height: 140)

            // Inner content
            VStack(spacing: 8) {
                Image(systemName: statusIcon)
                    .font(.system(size: 36, weight: .medium))
                    .foregroundColor(statusColor)

                Text(connectionManager.state.rawValue)
                    .font(.system(size: 14, weight: .medium))
                    .foregroundColor(.white.opacity(0.8))

                if connectionManager.isConnected {
                    Text(connectionManager.formatDuration())
                        .font(.system(size: 12, design: .monospaced))
                        .foregroundColor(.white.opacity(0.6))
                }
            }
        }
        .animation(.easeInOut(duration: 0.3), value: connectionManager.state)
    }

    private var statusColor: Color {
        switch connectionManager.state {
        case .connected:
            return Color(hex: "00ff88")
        case .connecting, .disconnecting:
            return Color(hex: "ffa500")
        case .error:
            return Color(hex: "ff4444")
        case .disconnected:
            return Color.gray
        }
    }

    private var statusIcon: String {
        switch connectionManager.state {
        case .connected:
            return "checkmark.shield.fill"
        case .connecting:
            return "arrow.triangle.2.circlepath"
        case .disconnecting:
            return "xmark.shield"
        case .error:
            return "exclamationmark.shield"
        case .disconnected:
            return "shield.slash"
        }
    }

    // MARK: - Connect Button
    private var connectButton: some View {
        Button(action: {
            connectionManager.toggleConnection()
        }) {
            HStack(spacing: 12) {
                if connectionManager.isConnecting {
                    ProgressView()
                        .scaleEffect(0.8)
                        .tint(.white)
                } else {
                    Image(systemName: connectionManager.isConnected ? "stop.fill" : "play.fill")
                        .font(.system(size: 16, weight: .semibold))
                }

                Text(connectionManager.isConnected ? "Disconnect" : "Connect")
                    .font(.system(size: 16, weight: .semibold))
            }
            .foregroundColor(.white)
            .frame(width: 200, height: 50)
            .background(
                LinearGradient(
                    colors: connectionManager.isConnected
                        ? [Color(hex: "ff4444"), Color(hex: "cc0000")]
                        : [Color(hex: "00d4ff"), Color(hex: "7c3aed")],
                    startPoint: .leading,
                    endPoint: .trailing
                )
            )
            .cornerRadius(25)
            .shadow(color: (connectionManager.isConnected ? Color(hex: "ff4444") : Color(hex: "00d4ff")).opacity(0.4), radius: 10, y: 4)
        }
        .buttonStyle(.plain)
        .scaleEffect(isHovering ? 1.02 : 1.0)
        .animation(.easeInOut(duration: 0.2), value: isHovering)
        .onHover { hovering in
            isHovering = hovering
        }
        .disabled(connectionManager.state == .connecting || connectionManager.state == .disconnecting)
    }

    // MARK: - Stats View
    private var statsView: some View {
        HStack(spacing: 20) {
            statCard(
                icon: "arrow.up.circle.fill",
                label: "Upload",
                value: connectionManager.formatBytes(connectionManager.bytesUp),
                color: Color(hex: "00d4ff")
            )

            statCard(
                icon: "arrow.down.circle.fill",
                label: "Download",
                value: connectionManager.formatBytes(connectionManager.bytesDown),
                color: Color(hex: "00ff88")
            )

            statCard(
                icon: "clock.fill",
                label: "Latency",
                value: "\(connectionManager.latencyMs) ms",
                color: Color(hex: "ffa500")
            )
        }
        .transition(.opacity.combined(with: .move(edge: .top)))
    }

    private func statCard(icon: String, label: String, value: String, color: Color) -> some View {
        VStack(spacing: 6) {
            Image(systemName: icon)
                .font(.system(size: 18))
                .foregroundColor(color)

            Text(value)
                .font(.system(size: 13, weight: .semibold, design: .monospaced))
                .foregroundColor(.white)

            Text(label)
                .font(.system(size: 10))
                .foregroundColor(.white.opacity(0.5))
        }
        .frame(width: 90, height: 70)
        .background(Color.white.opacity(0.05))
        .cornerRadius(12)
    }

    // MARK: - Location Selector (Dynamic from Network)
    private var locationSelector: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("Exit Location")
                    .font(.system(size: 12, weight: .medium))
                    .foregroundColor(.white.opacity(0.6))

                Spacer()

                Text("\(connectionManager.availableExits.count) exits available")
                    .font(.system(size: 10))
                    .foregroundColor(.white.opacity(0.4))
            }

            Menu {
                // Auto option
                Button(action: {
                    connectionManager.selectedCountry = "Auto"
                }) {
                    HStack {
                        Text("🌍 Automatic (Best)")
                        if connectionManager.selectedCountry == "Auto" {
                            Image(systemName: "checkmark")
                        }
                    }
                }

                Divider()

                // Dynamic countries from network
                ForEach(sortedCountries, id: \.key) { country, exits in
                    let info = connectionManager.getCountryInfo(country)
                    let avgLatency = exits.map { $0.latencyMs }.reduce(0, +) / max(exits.count, 1)

                    Button(action: {
                        connectionManager.selectedCountry = country
                    }) {
                        HStack {
                            Text("\(info.flag) \(info.name)")
                            Spacer()
                            Text("\(exits.count) exits")
                                .foregroundColor(.secondary)
                            Text("~\(avgLatency) ms")
                                .foregroundColor(.secondary)
                            if connectionManager.selectedCountry == country {
                                Image(systemName: "checkmark")
                            }
                        }
                    }
                }
            } label: {
                HStack {
                    let info = connectionManager.getCountryInfo(connectionManager.selectedCountry)
                    Text(info.flag)
                        .font(.system(size: 20))

                    VStack(alignment: .leading, spacing: 2) {
                        Text(info.name)
                            .font(.system(size: 14, weight: .medium))
                            .foregroundColor(.white)

                        if connectionManager.isConnected {
                            Text("\(connectionManager.exitIP) • \(connectionManager.exitRegion)")
                                .font(.system(size: 11, design: .monospaced))
                                .foregroundColor(.white.opacity(0.5))
                        } else if connectionManager.selectedCountry != "Auto",
                                  let exits = connectionManager.exitsByCountry[connectionManager.selectedCountry] {
                            Text("\(exits.count) exit nodes")
                                .font(.system(size: 11))
                                .foregroundColor(.white.opacity(0.5))
                        }
                    }

                    Spacer()

                    Image(systemName: "chevron.down")
                        .font(.system(size: 12, weight: .medium))
                        .foregroundColor(.white.opacity(0.5))
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
                .background(Color.white.opacity(0.08))
                .cornerRadius(12)
            }
            .menuStyle(.borderlessButton)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// Countries sorted by lowest latency
    private var sortedCountries: [(key: String, value: [ExitNode])] {
        connectionManager.exitsByCountry.sorted { a, b in
            let avgA = a.value.map { $0.latencyMs }.reduce(0, +) / max(a.value.count, 1)
            let avgB = b.value.map { $0.latencyMs }.reduce(0, +) / max(b.value.count, 1)
            return avgA < avgB
        }
    }
}

// MARK: - Color Extension
extension Color {
    init(hex: String) {
        let hex = hex.trimmingCharacters(in: CharacterSet.alphanumerics.inverted)
        var int: UInt64 = 0
        Scanner(string: hex).scanHexInt64(&int)
        let a, r, g, b: UInt64
        switch hex.count {
        case 3: // RGB (12-bit)
            (a, r, g, b) = (255, (int >> 8) * 17, (int >> 4 & 0xF) * 17, (int & 0xF) * 17)
        case 6: // RGB (24-bit)
            (a, r, g, b) = (255, int >> 16, int >> 8 & 0xFF, int & 0xFF)
        case 8: // ARGB (32-bit)
            (a, r, g, b) = (int >> 24, int >> 16 & 0xFF, int >> 8 & 0xFF, int & 0xFF)
        default:
            (a, r, g, b) = (1, 1, 1, 0)
        }
        self.init(
            .sRGB,
            red: Double(r) / 255,
            green: Double(g) / 255,
            blue:  Double(b) / 255,
            opacity: Double(a) / 255
        )
    }
}

#Preview {
    MainView()
        .environmentObject(ConnectionManager.shared)
}
