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
            } else if !connectionManager.isUnlocked {
                // Identity exists but locked - show unlock view
                UnlockView()
            } else {
                // Identity unlocked - show main view
                MainView()
            }
        }
        .animation(.easeInOut(duration: 0.3), value: connectionManager.hasIdentity)
        .animation(.easeInOut(duration: 0.3), value: connectionManager.isUnlocked)
    }
}

/// View to unlock existing identity
struct UnlockView: View {
    @EnvironmentObject var connectionManager: ConnectionManager
    @State private var passphrase: String = ""
    @State private var isUnlocking: Bool = false
    @State private var errorMessage: String = ""

    var body: some View {
        VStack(spacing: 0) {
            VStack(spacing: 16) {
                MESHXLogo(size: 64)

                Text("MESHX")
                    .font(.system(size: 28, weight: .bold, design: .rounded))
                    .foregroundColor(.white)
            }
            .padding(.top, 50)

            Spacer()

            VStack(spacing: 24) {
                Image(systemName: "lock.fill")
                    .font(.system(size: 48))
                    .foregroundColor(Color(hex: "00d4ff"))

                Text("Unlock Identity")
                    .font(.system(size: 20, weight: .semibold))
                    .foregroundColor(.white)

                Text("Enter your passphrase to unlock your MESHX identity.")
                    .font(.system(size: 13))
                    .foregroundColor(.white.opacity(0.6))
                    .multilineTextAlignment(.center)

                VStack(alignment: .leading, spacing: 8) {
                    SecureField("Passphrase", text: $passphrase)
                        .textFieldStyle(.plain)
                        .padding(14)
                        .background(Color.white.opacity(0.05))
                        .cornerRadius(10)
                        .foregroundColor(.white)
                        .onSubmit {
                            unlock()
                        }

                    if !errorMessage.isEmpty {
                        Text(errorMessage)
                            .font(.system(size: 12))
                            .foregroundColor(.red)
                    }
                }
                .frame(width: 280)

                Button(action: unlock) {
                    HStack {
                        if isUnlocking {
                            ProgressView()
                                .scaleEffect(0.8)
                                .tint(.white)
                        }
                        Text(isUnlocking ? "Unlocking..." : "Unlock")
                            .font(.system(size: 16, weight: .semibold))
                    }
                    .foregroundColor(.white)
                    .frame(width: 200, height: 48)
                    .background(
                        LinearGradient(
                            colors: [Color(hex: "00d4ff"), Color(hex: "7c3aed")],
                            startPoint: .leading,
                            endPoint: .trailing
                        )
                    )
                    .cornerRadius(24)
                }
                .buttonStyle(.plain)
                .disabled(passphrase.isEmpty || isUnlocking)
            }

            Spacer()

            Button("Reset Identity") {
                try? connectionManager.deleteIdentity()
            }
            .font(.system(size: 12))
            .foregroundColor(.white.opacity(0.4))
            .buttonStyle(.plain)
            .padding(.bottom, 30)
        }
        .frame(width: 400, height: 500)
        .background(
            LinearGradient(
                colors: [Color(hex: "1a1a2e"), Color(hex: "16213e")],
                startPoint: .top,
                endPoint: .bottom
            )
        )
    }

    private func unlock() {
        errorMessage = ""
        isUnlocking = true

        Task {
            do {
                try await connectionManager.unlock(passphrase: passphrase)
            } catch {
                await MainActor.run {
                    errorMessage = error.localizedDescription
                }
            }
            await MainActor.run {
                isUnlocking = false
            }
        }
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

/// Menu bar icon - 3D mesh cube design matching MESHX brand
struct MenuBarIcon: View {
    let isConnected: Bool

    var body: some View {
        Canvas { context, size in
            let w = size.width
            let h = size.height
            let color: Color = isConnected ? .green : .gray
            let lineWidth: CGFloat = 1.2
            let nodeRadius: CGFloat = 1.2
            let centerNodeRadius: CGFloat = 1.5

            // Scale factors for 18x18 icon
            // Original viewBox: 0 0 18 18
            // Points: top(9,2), left(2,5.5), right(16,5.5), center(9,9),
            //         bottomLeft(2,12.5), bottomRight(16,12.5), bottom(9,16)

            let top = CGPoint(x: w * 0.5, y: h * 0.11)           // 9/18, 2/18
            let left = CGPoint(x: w * 0.11, y: h * 0.31)         // 2/18, 5.5/18
            let right = CGPoint(x: w * 0.89, y: h * 0.31)        // 16/18, 5.5/18
            let center = CGPoint(x: w * 0.5, y: h * 0.5)         // 9/18, 9/18
            let bottomLeft = CGPoint(x: w * 0.11, y: h * 0.69)   // 2/18, 12.5/18
            let bottomRight = CGPoint(x: w * 0.89, y: h * 0.69)  // 16/18, 12.5/18
            let bottom = CGPoint(x: w * 0.5, y: h * 0.89)        // 9/18, 16/18

            // Draw 3D mesh cube edges
            var meshPath = Path()

            // Top layer (diamond)
            meshPath.move(to: top)
            meshPath.addLine(to: left)
            meshPath.addLine(to: center)
            meshPath.addLine(to: right)
            meshPath.closeSubpath()

            // Left side
            meshPath.move(to: left)
            meshPath.addLine(to: bottomLeft)
            meshPath.addLine(to: bottom)
            meshPath.addLine(to: center)

            // Right side
            meshPath.move(to: right)
            meshPath.addLine(to: bottomRight)
            meshPath.addLine(to: bottom)
            meshPath.addLine(to: center)

            context.stroke(meshPath, with: .color(color), style: StrokeStyle(lineWidth: lineWidth, lineJoin: .round))

            // Draw connection nodes
            let nodes = [top, left, right, bottomLeft, bottomRight, bottom]
            for node in nodes {
                let rect = CGRect(
                    x: node.x - nodeRadius,
                    y: node.y - nodeRadius,
                    width: nodeRadius * 2,
                    height: nodeRadius * 2
                )
                context.fill(Path(ellipseIn: rect), with: .color(color))
            }

            // Center node (slightly larger)
            let centerRect = CGRect(
                x: center.x - centerNodeRadius,
                y: center.y - centerNodeRadius,
                width: centerNodeRadius * 2,
                height: centerNodeRadius * 2
            )
            context.fill(Path(ellipseIn: centerRect), with: .color(color))
        }
        .frame(width: 18, height: 18)
    }
}
