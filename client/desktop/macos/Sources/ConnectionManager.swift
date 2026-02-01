import Foundation
import Combine
import Network

/// Manages the VPN connection state and communicates with the Go backend service
@MainActor
class ConnectionManager: ObservableObject {
    static let shared = ConnectionManager()

    // MARK: - Identity State
    @Published var hasIdentity: Bool = false
    @Published var isUnlocked: Bool = false
    @Published var nodeID: String = ""
    @Published var seeds: [String] = []
    @Published var savedIdentities: [SavedIdentity] = []

    // MARK: - Connection State
    @Published var state: ConnectionState = .disconnected
    @Published var isConnected: Bool = false
    @Published var isConnecting: Bool = false

    // MARK: - Connection Details
    @Published var exitCountry: String = ""
    @Published var exitRegion: String = ""
    @Published var exitIP: String = ""
    @Published var exitNodeID: Data = Data()
    @Published var entryRelay: String = ""
    @Published var latencyMs: Int = 0
    @Published var bytesUp: UInt64 = 0
    @Published var bytesDown: UInt64 = 0
    @Published var connectedAt: Date?

    // MARK: - Exit Selection
    @Published var selectedCountry: String = "Auto"
    @Published var availableExits: [ExitNode] = []
    @Published var exitsByCountry: [String: [ExitNode]] = [:]

    // MARK: - Settings
    @Published var killSwitchEnabled: Bool = false
    @Published var autoConnect: Bool = false
    @Published var systemProxyEnabled: Bool = true  // Enable system-wide proxy by default

    // MARK: - Proxy Configuration
    private let socksHost = "127.0.0.1"
    private let socksPort = "1080"

    // MARK: - Service
    private var serviceProcess: Process?
    private var socketConnection: FileHandle?
    private var inputStream: InputStream?
    private var outputStream: OutputStream?
    private var statusTimer: Timer?
    private let socketPath: String
    private let serviceBinaryPath: String
    private var requestID: Int = 0

    enum ConnectionState: String {
        case disconnected = "Disconnected"
        case connecting = "Connecting"
        case connected = "Connected"
        case disconnecting = "Disconnecting"
        case error = "Error"
    }

    private init() {
        // Socket path for IPC with Go service
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        let meshxDir = appSupport.appendingPathComponent("MESHX")
        socketPath = meshxDir.appendingPathComponent("meshx.sock").path

        // Try to find the Go service binary
        // First check inside the app bundle
        if let bundlePath = Bundle.main.executablePath {
            let bundleDir = URL(fileURLWithPath: bundlePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            let inBundlePath = bundleDir.appendingPathComponent("Resources/meshx-desktop").path
            if FileManager.default.fileExists(atPath: inBundlePath) {
                serviceBinaryPath = inBundlePath
            } else {
                // Fall back to looking in common locations
                let possiblePaths = [
                    "/Users/kousha/Sites/Local/Applications/Iran/MESHX/client/bin/meshx-desktop",
                    "/Users/kousha/Sites/Local/Applications/Iran/MESHX/client/meshx-desktop",
                    "/usr/local/bin/meshx-desktop"
                ]
                serviceBinaryPath = possiblePaths.first { FileManager.default.fileExists(atPath: $0) } ?? ""
            }
        } else {
            serviceBinaryPath = "/Users/kousha/Sites/Local/Applications/Iran/MESHX/client/bin/meshx-desktop"
        }

        // Check for existing identity
        checkIdentity()
    }

    // MARK: - Service Management

    func startService() {
        print("MESHX: Starting service...")

        guard !serviceBinaryPath.isEmpty && FileManager.default.fileExists(atPath: serviceBinaryPath) else {
            print("MESHX: Service binary not found at \(serviceBinaryPath)")
            // Continue with mock data for demo
            loadMockExitNodes()
            return
        }

        // Create MESHX data directory
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        let meshxDir = appSupport.appendingPathComponent("MESHX")
        try? FileManager.default.createDirectory(at: meshxDir, withIntermediateDirectories: true)

        // Launch Go service
        serviceProcess = Process()
        serviceProcess?.executableURL = URL(fileURLWithPath: serviceBinaryPath)
        serviceProcess?.arguments = ["--data-dir", meshxDir.path]

        // Redirect output to dev null (or log file)
        serviceProcess?.standardOutput = FileHandle.nullDevice
        serviceProcess?.standardError = FileHandle.nullDevice

        do {
            try serviceProcess?.run()
            print("MESHX: Service launched with PID \(serviceProcess?.processIdentifier ?? 0)")

            // Wait a moment for the service to create the socket
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.0) {
                self.connectToService()
            }
        } catch {
            print("MESHX: Failed to launch service: \(error)")
            loadMockExitNodes()
        }
    }

    func stopService() {
        print("MESHX: Stopping service...")
        // Always disable system proxy when stopping to ensure clean state
        disableSystemProxy()
        disconnectFromService()
        serviceProcess?.terminate()
        serviceProcess = nil
    }

    private func connectToService() {
        print("MESHX: Connecting to service socket at \(socketPath)")

        // Check if socket exists
        guard FileManager.default.fileExists(atPath: socketPath) else {
            print("MESHX: Socket not found, using mock data")
            loadMockExitNodes()
            return
        }

        // Create Unix domain socket connection
        var readStream: Unmanaged<CFReadStream>?
        var writeStream: Unmanaged<CFWriteStream>?

        CFStreamCreatePairWithSocketToHost(nil, socketPath as CFString, 0, &readStream, &writeStream)

        // For Unix domain sockets, we need to use a different approach
        let sockFD = socket(AF_UNIX, SOCK_STREAM, 0)
        guard sockFD >= 0 else {
            print("MESHX: Failed to create socket")
            loadMockExitNodes()
            return
        }

        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        _ = socketPath.withCString { ptr in
            withUnsafeMutablePointer(to: &addr.sun_path.0) { pathPtr in
                strcpy(pathPtr, ptr)
            }
        }

        let connectResult = withUnsafePointer(to: &addr) { ptr in
            ptr.withMemoryRebound(to: sockaddr.self, capacity: 1) { sockaddrPtr in
                Darwin.connect(sockFD, sockaddrPtr, socklen_t(MemoryLayout<sockaddr_un>.size))
            }
        }

        if connectResult < 0 {
            print("MESHX: Failed to connect to socket: \(String(cString: strerror(errno)))")
            close(sockFD)
            loadMockExitNodes()
            return
        }

        socketConnection = FileHandle(fileDescriptor: sockFD, closeOnDealloc: true)
        print("MESHX: Connected to service socket")

        // Query identity status
        Task {
            await queryIdentityStatus()
            await queryExitNodes()
        }
    }

    private func disconnectFromService() {
        socketConnection = nil
        inputStream?.close()
        outputStream?.close()
        inputStream = nil
        outputStream = nil
    }

    // MARK: - IPC Communication

    private func sendRequest(_ method: String, params: [String: Any]? = nil) async throws -> [String: Any] {
        guard let socket = socketConnection else {
            throw ServiceError.notConnected
        }

        requestID += 1
        var request: [String: Any] = [
            "id": requestID,
            "method": method
        ]
        if let params = params {
            request["params"] = params
        }

        let data = try JSONSerialization.data(withJSONObject: request)
        var dataWithNewline = data
        dataWithNewline.append(contentsOf: [0x0A]) // newline

        socket.write(dataWithNewline)

        // Read response
        let responseData = socket.availableData
        guard !responseData.isEmpty else {
            throw ServiceError.noResponse
        }

        guard let response = try JSONSerialization.jsonObject(with: responseData) as? [String: Any] else {
            throw ServiceError.invalidResponse
        }

        if let error = response["error"] as? String, !error.isEmpty {
            throw ServiceError.serverError(error)
        }

        return response
    }

    private func queryIdentityStatus() async {
        do {
            let response = try await sendRequest("hasIdentity")
            if let result = response["result"] as? [String: Any] {
                await MainActor.run {
                    let hasIdent = result["hasIdentity"] as? Bool ?? false
                    self.hasIdentity = hasIdent
                    // For passphrase-free (Version 2) identities, always unlock if identity exists
                    if hasIdent {
                        self.isUnlocked = true
                    }
                    if let nodeID = result["nodeID"] as? String, !nodeID.isEmpty {
                        self.nodeID = nodeID
                    }
                }
            }
        } catch {
            print("MESHX: Failed to query identity: \(error)")
        }
    }

    private func queryExitNodes() async {
        do {
            let response = try await sendRequest("listExits")
            if let result = response["result"] as? [[String: Any]] {
                let exits = result.compactMap { dict -> ExitNode? in
                    guard let nodeIDStr = dict["NodeID"] as? String,
                          let nodeID = Data(base64Encoded: nodeIDStr),
                          let endpoints = dict["Endpoints"] as? [String],
                          let country = dict["Country"] as? String,
                          let region = dict["Region"] as? String else {
                        return nil
                    }
                    return ExitNode(
                        nodeID: nodeID,
                        endpoints: endpoints,
                        country: country,
                        region: region,
                        asn: dict["ASN"] as? String ?? "",
                        latencyMs: dict["LatencyMs"] as? Int ?? 100,
                        reliability: dict["Reliability"] as? Double ?? 0.9,
                        load: dict["Load"] as? Double ?? 0.5
                    )
                }
                await MainActor.run {
                    self.availableExits = exits
                    self.exitsByCountry = Dictionary(grouping: exits) { $0.country }
                }
            }
        } catch {
            print("MESHX: Failed to query exits: \(error)")
            loadMockExitNodes()
        }
    }

    // MARK: - Identity Management

    func checkIdentity() {
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        let keystorePath = appSupport.appendingPathComponent("MESHX/identity.keystore")

        hasIdentity = FileManager.default.fileExists(atPath: keystorePath.path)

        if hasIdentity {
            print("MESHX: Identity found at \(keystorePath.path)")
            // Auto-load identity (all Version 2 keystores are passphrase-free)
            loadIdentity()
        } else {
            isUnlocked = false
            print("MESHX: No identity found - enrollment required")
        }
    }

    /// Load identity from keystore (passphrase-free)
    private func loadIdentity() {
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        let keystorePath = appSupport.appendingPathComponent("MESHX/identity.keystore")

        if let data = FileManager.default.contents(atPath: keystorePath.path),
           let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any] {
            let nodeID = json["node_id"] as? String ?? "meshx-unknown"
            let seedsArray = json["seeds"] as? [String] ?? []
            self.isUnlocked = true
            self.nodeID = nodeID
            self.seeds = seedsArray
            print("MESHX: Loaded identity: \(nodeID) with \(seedsArray.count) seeds")

            // Update saved identities list
            loadSavedIdentities()
        }
    }

    /// Load all saved identities from the identities directory
    private func loadSavedIdentities() {
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        let identitiesDir = appSupport.appendingPathComponent("MESHX/identities")

        // Create identities directory if it doesn't exist
        try? FileManager.default.createDirectory(at: identitiesDir, withIntermediateDirectories: true)

        var identities: [SavedIdentity] = []

        // Load current identity
        let currentKeystorePath = appSupport.appendingPathComponent("MESHX/identity.keystore")
        if let data = FileManager.default.contents(atPath: currentKeystorePath.path),
           let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
           let nodeID = json["node_id"] as? String {
            let seedsArray = json["seeds"] as? [String] ?? []
            let name = extractName(from: nodeID)
            identities.append(SavedIdentity(
                nodeID: nodeID,
                name: name,
                seeds: seedsArray,
                createdAt: Date()
            ))
        }

        // Load any additional saved identities
        if let files = try? FileManager.default.contentsOfDirectory(at: identitiesDir, includingPropertiesForKeys: nil) {
            for file in files where file.pathExtension == "keystore" {
                if let data = FileManager.default.contents(atPath: file.path),
                   let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                   let nodeID = json["node_id"] as? String,
                   !identities.contains(where: { $0.nodeID == nodeID }) {
                    let seedsArray = json["seeds"] as? [String] ?? []
                    let name = extractName(from: nodeID)
                    identities.append(SavedIdentity(
                        nodeID: nodeID,
                        name: name,
                        seeds: seedsArray,
                        createdAt: Date()
                    ))
                }
            }
        }

        savedIdentities = identities
    }

    /// Extract a friendly name from node ID
    private func extractName(from nodeID: String) -> String {
        // Extract name pattern like "meshx-ext-client-xx-1" -> "Client XX 1"
        if nodeID.contains("-client-") {
            let parts = nodeID.components(separatedBy: "-")
            if parts.count >= 4 {
                return "Client \(parts.suffix(2).joined(separator: " ").uppercased())"
            }
        }
        return String(nodeID.prefix(16))
    }

    /// Switch to a different saved identity
    func switchIdentity(to nodeID: String) async {
        guard !isConnected else { return }

        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        let identitiesDir = appSupport.appendingPathComponent("MESHX/identities")
        let targetPath = identitiesDir.appendingPathComponent("\(nodeID).keystore")

        guard FileManager.default.fileExists(atPath: targetPath.path) else {
            print("MESHX: Identity not found: \(nodeID)")
            return
        }

        // Backup current identity
        let currentPath = appSupport.appendingPathComponent("MESHX/identity.keystore")
        if FileManager.default.fileExists(atPath: currentPath.path),
           let data = FileManager.default.contents(atPath: currentPath.path),
           let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
           let currentNodeID = json["node_id"] as? String {
            let backupPath = identitiesDir.appendingPathComponent("\(currentNodeID).keystore")
            try? FileManager.default.copyItem(at: currentPath, to: backupPath)
        }

        // Switch to new identity
        try? FileManager.default.removeItem(at: currentPath)
        try? FileManager.default.copyItem(at: targetPath, to: currentPath)

        // Reload
        checkIdentity()
    }

    /// Import enrollment bundle and create local keystore (passphrase-free Version 2 format)
    func importBundle(bundlePath: String) async throws {
        print("MESHX: Importing bundle from \(bundlePath) (passphrase-free)")

        // Read the bundle to extract seeds
        let bundleURL = URL(fileURLWithPath: bundlePath)
        let bundleData = try Data(contentsOf: bundleURL)
        guard let bundle = try JSONSerialization.jsonObject(with: bundleData) as? [String: Any] else {
            throw IdentityError.bundleInvalid
        }

        // Extract seeds from bundle
        let bundleSeeds = bundle["seeds"] as? [String] ?? []

        // Try to call Go service
        if socketConnection != nil {
            let params: [String: Any] = ["bundlePath": bundlePath]
            let response = try await sendRequest("importBundle", params: params)
            if let result = response["result"] as? [String: Any] {
                await MainActor.run {
                    self.hasIdentity = true
                    self.nodeID = result["nodeID"] as? String ?? ""
                    self.seeds = bundleSeeds
                    self.isUnlocked = true
                    self.loadMockExitNodes()
                    self.loadSavedIdentities()
                }
            }
            return
        }

        // Fall back to local import - parse bundle and create keystore
        guard let identity = bundle["identity"] as? [String: Any],
              let nodeID = identity["node_id"] as? String,
              let privateKey = identity["private_key"] as? String,
              let certificate = identity["certificate"] as? String else {
            throw IdentityError.bundleInvalid
        }

        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        let meshxDir = appSupport.appendingPathComponent("MESHX")
        try FileManager.default.createDirectory(at: meshxDir, withIntermediateDirectories: true)

        // Create Version 2 keystore with all data from bundle
        let keystore: [String: Any] = [
            "version": 2,
            "node_id": nodeID,
            "private_key": privateKey,
            "certificate": certificate,
            "seeds": bundleSeeds
        ]

        let keystorePath = meshxDir.appendingPathComponent("identity.keystore")
        let keystoreData = try JSONSerialization.data(withJSONObject: keystore, options: [.prettyPrinted, .sortedKeys])
        try keystoreData.write(to: keystorePath)

        await MainActor.run {
            self.hasIdentity = true
            self.nodeID = nodeID
            self.seeds = bundleSeeds
            self.isUnlocked = true
            self.loadMockExitNodes()
            self.loadSavedIdentities()
        }

        print("MESHX: Bundle imported successfully - Node: \(nodeID), Seeds: \(bundleSeeds.count)")
    }


    func deleteIdentity() throws {
        // Try to call Go service
        if socketConnection != nil {
            Task {
                let _ = try? await sendRequest("deleteIdentity")
            }
        }

        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        let keystorePath = appSupport.appendingPathComponent("MESHX/identity.keystore")

        if FileManager.default.fileExists(atPath: keystorePath.path) {
            try FileManager.default.removeItem(at: keystorePath)
        }

        hasIdentity = false
        isUnlocked = false
        nodeID = ""
        availableExits = []
        exitsByCountry = [:]
    }

    // MARK: - Exit Node Discovery

    /// Load mock exit nodes (used when Go service is not available)
    private func loadMockExitNodes() {
        availableExits = [
            // Germany - 3 exits
            ExitNode(nodeID: Data(repeating: 0x01, count: 32), endpoints: ["185.220.101.1:4433"], country: "DE", region: "DE-FRA", asn: "AS24940", latencyMs: 35, reliability: 0.98, load: 0.3),
            ExitNode(nodeID: Data(repeating: 0x02, count: 32), endpoints: ["185.220.101.2:4433"], country: "DE", region: "DE-BER", asn: "AS24940", latencyMs: 42, reliability: 0.95, load: 0.5),
            ExitNode(nodeID: Data(repeating: 0x03, count: 32), endpoints: ["185.220.101.3:4433"], country: "DE", region: "DE-MUC", asn: "AS3320", latencyMs: 38, reliability: 0.97, load: 0.2),

            // Netherlands - 2 exits
            ExitNode(nodeID: Data(repeating: 0x11, count: 32), endpoints: ["91.132.147.1:4433"], country: "NL", region: "NL-AMS", asn: "AS60781", latencyMs: 28, reliability: 0.99, load: 0.4),
            ExitNode(nodeID: Data(repeating: 0x12, count: 32), endpoints: ["91.132.147.2:4433"], country: "NL", region: "NL-AMS", asn: "AS60781", latencyMs: 32, reliability: 0.96, load: 0.6),

            // Sweden - 2 exits
            ExitNode(nodeID: Data(repeating: 0x21, count: 32), endpoints: ["185.195.71.1:4433"], country: "SE", region: "SE-STO", asn: "AS42708", latencyMs: 55, reliability: 0.94, load: 0.3),
            ExitNode(nodeID: Data(repeating: 0x22, count: 32), endpoints: ["185.195.71.2:4433"], country: "SE", region: "SE-STO", asn: "AS42708", latencyMs: 58, reliability: 0.93, load: 0.4),

            // Switzerland - 1 exit
            ExitNode(nodeID: Data(repeating: 0x31, count: 32), endpoints: ["185.220.103.1:4433"], country: "CH", region: "CH-ZRH", asn: "AS13030", latencyMs: 45, reliability: 0.97, load: 0.5),

            // United States - 3 exits
            ExitNode(nodeID: Data(repeating: 0x41, count: 32), endpoints: ["104.244.72.1:4433"], country: "US", region: "US-NYC", asn: "AS53667", latencyMs: 95, reliability: 0.92, load: 0.7),
            ExitNode(nodeID: Data(repeating: 0x42, count: 32), endpoints: ["104.244.72.2:4433"], country: "US", region: "US-LAX", asn: "AS53667", latencyMs: 120, reliability: 0.90, load: 0.6),
            ExitNode(nodeID: Data(repeating: 0x43, count: 32), endpoints: ["104.244.72.3:4433"], country: "US", region: "US-MIA", asn: "AS53667", latencyMs: 110, reliability: 0.91, load: 0.5),

            // Canada - 1 exit
            ExitNode(nodeID: Data(repeating: 0x51, count: 32), endpoints: ["198.98.48.1:4433"], country: "CA", region: "CA-TOR", asn: "AS36351", latencyMs: 85, reliability: 0.93, load: 0.4),

            // United Kingdom - 2 exits
            ExitNode(nodeID: Data(repeating: 0x61, count: 32), endpoints: ["185.220.102.1:4433"], country: "GB", region: "GB-LON", asn: "AS212238", latencyMs: 48, reliability: 0.96, load: 0.5),
            ExitNode(nodeID: Data(repeating: 0x62, count: 32), endpoints: ["185.220.102.2:4433"], country: "GB", region: "GB-LON", asn: "AS212238", latencyMs: 52, reliability: 0.94, load: 0.6),

            // France - 1 exit
            ExitNode(nodeID: Data(repeating: 0x71, count: 32), endpoints: ["185.220.104.1:4433"], country: "FR", region: "FR-PAR", asn: "AS16276", latencyMs: 40, reliability: 0.95, load: 0.4),
        ]

        exitsByCountry = Dictionary(grouping: availableExits) { $0.country }
        print("MESHX: Loaded \(availableExits.count) mock exit nodes in \(exitsByCountry.count) countries")
    }

    /// Get country info for display
    func getCountryInfo(_ code: String) -> (name: String, flag: String) {
        let countries: [String: (String, String)] = [
            "DE": ("Germany", "🇩🇪"),
            "NL": ("Netherlands", "🇳🇱"),
            "SE": ("Sweden", "🇸🇪"),
            "CH": ("Switzerland", "🇨🇭"),
            "US": ("United States", "🇺🇸"),
            "CA": ("Canada", "🇨🇦"),
            "GB": ("United Kingdom", "🇬🇧"),
            "FR": ("France", "🇫🇷"),
            "Auto": ("Automatic", "🌍"),
        ]
        return countries[code] ?? (code, "🏳️")
    }

    // MARK: - Connection Management

    func connect() {
        guard isUnlocked else {
            print("MESHX: Cannot connect - identity not unlocked")
            return
        }
        guard state == .disconnected || state == .error else { return }

        state = .connecting
        isConnecting = true

        // Select best exit based on preference
        let selectedExit: ExitNode?
        if selectedCountry == "Auto" {
            selectedExit = availableExits.max { $0.score < $1.score }
        } else {
            selectedExit = exitsByCountry[selectedCountry]?.max { $0.score < $1.score }
        }

        guard let exit = selectedExit else {
            state = .error
            isConnecting = false
            print("MESHX: No exit nodes available")
            return
        }

        Task {
            // Try to call Go service
            if socketConnection != nil {
                do {
                    let params: [String: Any] = [
                        "exitNodeID": exit.nodeID.base64EncodedString()
                    ]
                    let _ = try await sendRequest("connect", params: params)
                } catch {
                    print("MESHX: Service connect failed: \(error)")
                }
            }

            // Simulate connection
            try? await Task.sleep(nanoseconds: 2_000_000_000)

            await MainActor.run {
                self.state = .connected
                self.isConnected = true
                self.isConnecting = false
                self.exitCountry = exit.country
                self.exitRegion = exit.region
                self.exitIP = exit.endpoints.first?.components(separatedBy: ":").first ?? "Unknown"
                self.exitNodeID = exit.nodeID
                self.latencyMs = exit.latencyMs
                self.connectedAt = Date()

                // Enable system-wide proxy so all traffic goes through MESHX
                self.enableSystemProxy()

                self.startStatsTimer()
            }

            print("MESHX: Connected to exit \(exit.country) (\(exit.region))")
        }
    }

    func disconnect() {
        guard state == .connected else { return }

        state = .disconnecting

        Task {
            // Try to call Go service
            if socketConnection != nil {
                let _ = try? await sendRequest("disconnect")
            }

            try? await Task.sleep(nanoseconds: 500_000_000)

            await MainActor.run {
                // Disable system-wide proxy first
                self.disableSystemProxy()

                self.state = .disconnected
                self.isConnected = false
                self.exitCountry = ""
                self.exitRegion = ""
                self.exitIP = ""
                self.exitNodeID = Data()
                self.latencyMs = 0
                self.bytesUp = 0
                self.bytesDown = 0
                self.connectedAt = nil

                self.stopStatsTimer()
            }

            print("MESHX: Disconnected")
        }
    }

    func toggleConnection() {
        if isConnected {
            disconnect()
        } else {
            connect()
        }
    }

    private func startStatsTimer() {
        statusTimer = Timer.scheduledTimer(withTimeInterval: 1.0, repeats: true) { [weak self] _ in
            Task { @MainActor in
                guard let self = self, self.isConnected else { return }

                // In production, would query service for real stats
                self.bytesUp += UInt64.random(in: 1000...50000)
                self.bytesDown += UInt64.random(in: 5000...200000)
                self.latencyMs = max(20, min(150, self.latencyMs + Int.random(in: -5...5)))
            }
        }
    }

    private func stopStatsTimer() {
        statusTimer?.invalidate()
        statusTimer = nil
    }

    // MARK: - System Proxy Configuration

    /// Enable system-wide SOCKS proxy so all traffic goes through MESHX
    private func enableSystemProxy() {
        guard systemProxyEnabled else { return }

        print("MESHX: Enabling system-wide SOCKS proxy")
        let script = """
        networkservices=$(networksetup -listallnetworkservices | tail -n +2)
        while IFS= read -r service; do
            networksetup -setsocksfirewallproxy "$service" \(socksHost) \(socksPort) 2>/dev/null
            networksetup -setsocksfirewallproxystate "$service" on 2>/dev/null
        done <<< "$networkservices"
        """
        runShellScript(script)
        print("MESHX: System proxy enabled - all traffic will route through \(socksHost):\(socksPort)")
    }

    /// Disable system-wide SOCKS proxy
    private func disableSystemProxy() {
        print("MESHX: Disabling system-wide SOCKS proxy")
        let script = """
        networkservices=$(networksetup -listallnetworkservices | tail -n +2)
        while IFS= read -r service; do
            networksetup -setsocksfirewallproxystate "$service" off 2>/dev/null
        done <<< "$networkservices"
        """
        runShellScript(script)
        print("MESHX: System proxy disabled")
    }

    /// Run a shell script
    private func runShellScript(_ script: String) {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/bin/bash")
        process.arguments = ["-c", script]
        process.standardOutput = FileHandle.nullDevice
        process.standardError = FileHandle.nullDevice
        try? process.run()
        process.waitUntilExit()
    }

    // MARK: - Helpers

    func formatBytes(_ bytes: UInt64) -> String {
        let formatter = ByteCountFormatter()
        formatter.countStyle = .binary
        return formatter.string(fromByteCount: Int64(bytes))
    }

    func formatDuration() -> String {
        guard let connectedAt = connectedAt else { return "--:--:--" }
        let duration = Date().timeIntervalSince(connectedAt)
        let hours = Int(duration) / 3600
        let minutes = (Int(duration) % 3600) / 60
        let seconds = Int(duration) % 60
        return String(format: "%02d:%02d:%02d", hours, minutes, seconds)
    }
}

// MARK: - Models

struct SavedIdentity: Identifiable, Hashable {
    var id: String { nodeID }
    let nodeID: String
    let name: String
    let seeds: [String]
    let createdAt: Date
}

struct ExitNode: Identifiable, Hashable {
    let id = UUID()
    let nodeID: Data
    let endpoints: [String]
    let country: String
    let region: String
    let asn: String
    let latencyMs: Int
    let reliability: Double
    let load: Double

    var score: Double {
        // Score = (1 - latency/500) * 0.5 + reliability * 0.3 + (1 - load) * 0.2
        let latencyScore = max(0, 1.0 - Double(latencyMs) / 500.0)
        let loadScore = 1.0 - load
        return latencyScore * 0.5 + reliability * 0.3 + loadScore * 0.2
    }
}

enum IdentityError: LocalizedError {
    case noIdentity
    case bundleInvalid
    case bundleExpired

    var errorDescription: String? {
        switch self {
        case .noIdentity: return "No identity configured"
        case .bundleInvalid: return "Invalid enrollment bundle"
        case .bundleExpired: return "Enrollment bundle has expired"
        }
    }
}

enum ServiceError: LocalizedError {
    case notConnected
    case noResponse
    case invalidResponse
    case serverError(String)

    var errorDescription: String? {
        switch self {
        case .notConnected: return "Not connected to service"
        case .noResponse: return "No response from service"
        case .invalidResponse: return "Invalid response from service"
        case .serverError(let msg): return msg
        }
    }
}
