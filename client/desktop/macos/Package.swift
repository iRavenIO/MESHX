// swift-tools-version:5.9
import PackageDescription

let package = Package(
    name: "MESHXClient",
    platforms: [
        .macOS(.v14)
    ],
    products: [
        .executable(name: "MESHXClient", targets: ["MESHXClient"])
    ],
    targets: [
        .executableTarget(
            name: "MESHXClient",
            path: "Sources",
            exclude: ["Info.plist"]
        )
    ]
)
