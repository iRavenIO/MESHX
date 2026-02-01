import SwiftUI
import UniformTypeIdentifiers

struct OnboardingView: View {
    @EnvironmentObject var connectionManager: ConnectionManager
    @State private var currentStep: OnboardingStep = .welcome
    @State private var bundlePath: String = ""
    @State private var bundlePassphrase: String = ""
    @State private var localPassphrase: String = ""
    @State private var confirmPassphrase: String = ""
    @State private var isImporting: Bool = false
    @State private var errorMessage: String = ""
    @State private var showFilePicker: Bool = false

    enum OnboardingStep {
        case welcome
        case selectBundle
        case enterPassphrases
        case importing
        case complete
    }

    var body: some View {
        VStack(spacing: 0) {
            // Header with logo
            headerView

            // Content based on step
            Group {
                switch currentStep {
                case .welcome:
                    welcomeStep
                case .selectBundle:
                    selectBundleStep
                case .enterPassphrases:
                    enterPassphrasesStep
                case .importing:
                    importingStep
                case .complete:
                    completeStep
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .frame(width: 500, height: 550)
        .background(
            LinearGradient(
                colors: [Color(hex: "1a1a2e"), Color(hex: "16213e")],
                startPoint: .top,
                endPoint: .bottom
            )
        )
        .fileImporter(
            isPresented: $showFilePicker,
            allowedContentTypes: [UTType.json],
            allowsMultipleSelection: false
        ) { result in
            switch result {
            case .success(let files):
                if let file = files.first {
                    bundlePath = file.path
                    currentStep = .enterPassphrases
                }
            case .failure(let error):
                errorMessage = error.localizedDescription
            }
        }
    }

    // MARK: - Header
    private var headerView: some View {
        VStack(spacing: 16) {
            // MESHX Logo
            MESHXLogo(size: 64)

            Text("MESHX")
                .font(.system(size: 28, weight: .bold, design: .rounded))
                .foregroundColor(.white)

            Text("Secure Mesh VPN")
                .font(.system(size: 14))
                .foregroundColor(.white.opacity(0.6))
        }
        .padding(.top, 40)
        .padding(.bottom, 20)
    }

    // MARK: - Welcome Step
    private var welcomeStep: some View {
        VStack(spacing: 24) {
            Spacer()

            VStack(spacing: 12) {
                Text("Welcome to MESHX")
                    .font(.system(size: 22, weight: .semibold))
                    .foregroundColor(.white)

                Text("To join the MESHX network, you need an enrollment bundle issued by your network administrator.")
                    .font(.system(size: 14))
                    .foregroundColor(.white.opacity(0.7))
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, 40)
            }

            VStack(alignment: .leading, spacing: 12) {
                featureRow(icon: "lock.shield.fill", title: "End-to-End Encrypted", description: "All traffic encrypted with ChaCha20-Poly1305")
                featureRow(icon: "network", title: "Decentralized Network", description: "No single point of failure or control")
                featureRow(icon: "eye.slash.fill", title: "Zero Logging", description: "Your privacy is protected by design")
            }
            .padding(.horizontal, 40)

            Spacer()

            Button(action: {
                currentStep = .selectBundle
            }) {
                Text("Get Started")
                    .font(.system(size: 16, weight: .semibold))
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

            Spacer().frame(height: 40)
        }
    }

    private func featureRow(icon: String, title: String, description: String) -> some View {
        HStack(spacing: 16) {
            Image(systemName: icon)
                .font(.system(size: 20))
                .foregroundColor(Color(hex: "00d4ff"))
                .frame(width: 32)

            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.system(size: 13, weight: .medium))
                    .foregroundColor(.white)
                Text(description)
                    .font(.system(size: 11))
                    .foregroundColor(.white.opacity(0.5))
            }
        }
    }

    // MARK: - Select Bundle Step
    private var selectBundleStep: some View {
        VStack(spacing: 24) {
            Spacer()

            VStack(spacing: 12) {
                Image(systemName: "doc.badge.plus")
                    .font(.system(size: 48))
                    .foregroundColor(Color(hex: "00d4ff"))

                Text("Import Enrollment Bundle")
                    .font(.system(size: 20, weight: .semibold))
                    .foregroundColor(.white)

                Text("Select the enrollment bundle file (.json) provided by your administrator.")
                    .font(.system(size: 13))
                    .foregroundColor(.white.opacity(0.6))
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, 40)
            }

            // Drop zone
            Button(action: {
                showFilePicker = true
            }) {
                VStack(spacing: 12) {
                    Image(systemName: "arrow.down.doc.fill")
                        .font(.system(size: 32))
                        .foregroundColor(Color(hex: "7c3aed"))

                    Text("Click to select file")
                        .font(.system(size: 14, weight: .medium))
                        .foregroundColor(.white.opacity(0.8))

                    Text("or drag and drop here")
                        .font(.system(size: 12))
                        .foregroundColor(.white.opacity(0.5))
                }
                .frame(width: 300, height: 150)
                .background(Color.white.opacity(0.05))
                .overlay(
                    RoundedRectangle(cornerRadius: 12)
                        .stroke(style: StrokeStyle(lineWidth: 2, dash: [8]))
                        .foregroundColor(Color.white.opacity(0.2))
                )
                .cornerRadius(12)
            }
            .buttonStyle(.plain)

            if !errorMessage.isEmpty {
                Text(errorMessage)
                    .font(.system(size: 12))
                    .foregroundColor(.red)
            }

            Spacer()

            HStack {
                Button("Back") {
                    currentStep = .welcome
                }
                .buttonStyle(.plain)
                .foregroundColor(.white.opacity(0.6))
            }
            .padding(.bottom, 40)
        }
    }

    // MARK: - Enter Passphrases Step
    private var enterPassphrasesStep: some View {
        VStack(spacing: 24) {
            Spacer()

            VStack(spacing: 12) {
                Image(systemName: "key.fill")
                    .font(.system(size: 48))
                    .foregroundColor(Color(hex: "00d4ff"))

                Text("Set Up Security")
                    .font(.system(size: 20, weight: .semibold))
                    .foregroundColor(.white)
            }

            VStack(alignment: .leading, spacing: 20) {
                // Bundle file display
                VStack(alignment: .leading, spacing: 4) {
                    Text("Enrollment Bundle")
                        .font(.system(size: 11, weight: .medium))
                        .foregroundColor(.white.opacity(0.5))
                    HStack {
                        Image(systemName: "doc.fill")
                            .foregroundColor(Color(hex: "00d4ff"))
                        Text(URL(fileURLWithPath: bundlePath).lastPathComponent)
                            .font(.system(size: 13))
                            .foregroundColor(.white)
                        Spacer()
                        Button("Change") {
                            showFilePicker = true
                        }
                        .font(.system(size: 11))
                        .foregroundColor(Color(hex: "00d4ff"))
                        .buttonStyle(.plain)
                    }
                    .padding(12)
                    .background(Color.white.opacity(0.05))
                    .cornerRadius(8)
                }

                // Bundle passphrase
                VStack(alignment: .leading, spacing: 4) {
                    Text("Bundle Passphrase")
                        .font(.system(size: 11, weight: .medium))
                        .foregroundColor(.white.opacity(0.5))
                    SecureField("Enter passphrase from administrator", text: $bundlePassphrase)
                        .textFieldStyle(.plain)
                        .padding(12)
                        .background(Color.white.opacity(0.05))
                        .cornerRadius(8)
                        .foregroundColor(.white)
                }

                Divider()
                    .background(Color.white.opacity(0.1))

                // Local passphrase
                VStack(alignment: .leading, spacing: 4) {
                    Text("Create Local Passphrase")
                        .font(.system(size: 11, weight: .medium))
                        .foregroundColor(.white.opacity(0.5))
                    Text("This passphrase will protect your identity on this device. Minimum 16 characters.")
                        .font(.system(size: 10))
                        .foregroundColor(.white.opacity(0.4))
                    SecureField("Create a strong passphrase", text: $localPassphrase)
                        .textFieldStyle(.plain)
                        .padding(12)
                        .background(Color.white.opacity(0.05))
                        .cornerRadius(8)
                        .foregroundColor(.white)
                }

                // Confirm passphrase
                VStack(alignment: .leading, spacing: 4) {
                    Text("Confirm Passphrase")
                        .font(.system(size: 11, weight: .medium))
                        .foregroundColor(.white.opacity(0.5))
                    SecureField("Confirm your passphrase", text: $confirmPassphrase)
                        .textFieldStyle(.plain)
                        .padding(12)
                        .background(Color.white.opacity(0.05))
                        .cornerRadius(8)
                        .foregroundColor(.white)
                }
            }
            .padding(.horizontal, 40)

            if !errorMessage.isEmpty {
                Text(errorMessage)
                    .font(.system(size: 12))
                    .foregroundColor(.red)
            }

            Spacer()

            HStack(spacing: 16) {
                Button("Back") {
                    currentStep = .selectBundle
                }
                .buttonStyle(.plain)
                .foregroundColor(.white.opacity(0.6))

                Button(action: importBundle) {
                    Text("Import & Continue")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundColor(.white)
                        .padding(.horizontal, 24)
                        .padding(.vertical, 12)
                        .background(
                            LinearGradient(
                                colors: [Color(hex: "00d4ff"), Color(hex: "7c3aed")],
                                startPoint: .leading,
                                endPoint: .trailing
                            )
                        )
                        .cornerRadius(20)
                }
                .buttonStyle(.plain)
                .disabled(!canImport)
                .opacity(canImport ? 1.0 : 0.5)
            }
            .padding(.bottom, 40)
        }
    }

    private var canImport: Bool {
        !bundlePath.isEmpty &&
        !bundlePassphrase.isEmpty &&
        localPassphrase.count >= 16 &&
        localPassphrase == confirmPassphrase
    }

    private func importBundle() {
        errorMessage = ""

        guard localPassphrase == confirmPassphrase else {
            errorMessage = "Passphrases do not match"
            return
        }

        currentStep = .importing

        Task {
            do {
                try await connectionManager.importBundle(
                    bundlePath: bundlePath,
                    bundlePassphrase: bundlePassphrase,
                    localPassphrase: localPassphrase
                )
                await MainActor.run {
                    currentStep = .complete
                }
            } catch {
                await MainActor.run {
                    errorMessage = error.localizedDescription
                    currentStep = .enterPassphrases
                }
            }
        }
    }

    // MARK: - Importing Step
    private var importingStep: some View {
        VStack(spacing: 24) {
            Spacer()

            ProgressView()
                .scaleEffect(1.5)
                .tint(Color(hex: "00d4ff"))

            Text("Importing Identity...")
                .font(.system(size: 18, weight: .semibold))
                .foregroundColor(.white)

            Text("Decrypting and securing your identity on this device")
                .font(.system(size: 13))
                .foregroundColor(.white.opacity(0.6))

            Spacer()
        }
    }

    // MARK: - Complete Step
    private var completeStep: some View {
        VStack(spacing: 24) {
            Spacer()

            Image(systemName: "checkmark.circle.fill")
                .font(.system(size: 64))
                .foregroundColor(Color(hex: "00ff88"))

            Text("Setup Complete!")
                .font(.system(size: 22, weight: .semibold))
                .foregroundColor(.white)

            VStack(spacing: 8) {
                Text("Your Node ID")
                    .font(.system(size: 12))
                    .foregroundColor(.white.opacity(0.5))
                Text(connectionManager.nodeID)
                    .font(.system(size: 14, design: .monospaced))
                    .foregroundColor(Color(hex: "00d4ff"))
            }
            .padding(16)
            .background(Color.white.opacity(0.05))
            .cornerRadius(12)

            Text("You're ready to connect to the MESHX network.")
                .font(.system(size: 13))
                .foregroundColor(.white.opacity(0.6))

            Spacer()

            // The view will automatically switch to MainView
            // when hasIdentity && isUnlocked become true
        }
    }
}

// MARK: - MESHX Logo View
struct MESHXLogo: View {
    let size: CGFloat

    var body: some View {
        ZStack {
            // Outer hexagon
            HexagonShape()
                .stroke(
                    LinearGradient(
                        colors: [Color(hex: "7dd3fc"), Color(hex: "a78bfa")],
                        startPoint: .topLeading,
                        endPoint: .bottomTrailing
                    ),
                    lineWidth: 2
                )
                .frame(width: size, height: size)

            // Inner mesh network
            GeometryReader { geo in
                let center = CGPoint(x: geo.size.width / 2, y: geo.size.height / 2)
                let radius = min(geo.size.width, geo.size.height) * 0.35

                // Connection lines
                Path { path in
                    let nodes = meshNodes(center: center, radius: radius)
                    // Connect all nodes to center
                    for node in nodes {
                        path.move(to: center)
                        path.addLine(to: node)
                    }
                    // Connect adjacent outer nodes
                    for i in 0..<nodes.count {
                        if i < nodes.count - 1 {
                            path.move(to: nodes[i])
                            path.addLine(to: nodes[i + 1])
                        }
                    }
                }
                .stroke(Color(hex: "64748b"), lineWidth: 1.5)

                // Outer nodes
                ForEach(0..<5, id: \.self) { i in
                    let nodes = meshNodes(center: center, radius: radius)
                    Circle()
                        .fill(i < 2 ? Color(hex: "7dd3fc") : (i < 4 ? Color(hex: "a78bfa") : Color(hex: "4ade80")))
                        .frame(width: size * 0.12, height: size * 0.12)
                        .position(nodes[i])
                }

                // Center node
                Circle()
                    .fill(Color(hex: "f1f5f9"))
                    .frame(width: size * 0.15, height: size * 0.15)
                    .position(center)
            }
            .frame(width: size, height: size)
        }
    }

    private func meshNodes(center: CGPoint, radius: CGFloat) -> [CGPoint] {
        let angles: [Double] = [-90, -18, 54, 126, 198].map { $0 * .pi / 180 }
        return angles.map { angle in
            CGPoint(
                x: center.x + radius * cos(angle),
                y: center.y + radius * sin(angle)
            )
        }
    }
}

struct HexagonShape: Shape {
    func path(in rect: CGRect) -> Path {
        var path = Path()
        let center = CGPoint(x: rect.midX, y: rect.midY)
        let radius = min(rect.width, rect.height) / 2

        for i in 0..<6 {
            let angle = CGFloat(i) * .pi / 3 - .pi / 2
            let point = CGPoint(
                x: center.x + radius * cos(angle),
                y: center.y + radius * sin(angle)
            )
            if i == 0 {
                path.move(to: point)
            } else {
                path.addLine(to: point)
            }
        }
        path.closeSubpath()
        return path
    }
}

#Preview {
    OnboardingView()
        .environmentObject(ConnectionManager.shared)
}
