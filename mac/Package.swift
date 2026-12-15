// swift-tools-version: 6.0
// The mergefs menu-bar app for macOS: a thin client of the service's REST API. `make mac` builds bin/mergefs.app.
import PackageDescription

let package = Package(
    name: "mergefs-mac",
    platforms: [.macOS(.v14)],
    products: [.executable(name: "mergefs", targets: ["MergefsApp"])],
    targets: [
        // everything that can be tested without a screen: the client, the models, what the panel shows
        .target(name: "MergefsKit"),
        .executableTarget(name: "MergefsApp", dependencies: ["MergefsKit"]),
        .testTarget(name: "MergefsKitTests", dependencies: ["MergefsKit"]),
    ]
)
