// swift-tools-version: 6.2
import PackageDescription

// Language mode 5 keeps the AVFoundation/Speech callback code simple; revisit
// strict concurrency once the capture pipeline stabilises.
let package = Package(
    name: "MindmaxMac",
    platforms: [.macOS(.v26)],
    products: [.executable(name: "MindmaxMac", targets: ["MindmaxMac"])],
    targets: [
        .target(name: "MindmaxCore"),
        .executableTarget(name: "MindmaxMac", dependencies: ["MindmaxCore"]),
        .testTarget(name: "MindmaxCoreTests", dependencies: ["MindmaxCore"]),
    ],
    swiftLanguageModes: [.v5]
)
