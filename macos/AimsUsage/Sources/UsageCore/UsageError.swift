import Foundation

public enum UsageError: LocalizedError, Sendable {
    case unsupportedSchema
    case missingCLI
    case commandFailed(Int32)
    case outputTooLarge
    case timedOut
    case missingDataFolder
    case invalidDataFolder
    case invalidSearchFolder

    public var errorDescription: String? {
        switch self {
        case .unsupportedSchema: "Update Aims Usage to read this usage format."
        case .missingCLI: "Choose the aims executable in Settings, or build the bundled app."
        case .commandFailed(let code): "aims exited with status \(code). Check aims usage --json in Terminal."
        case .outputTooLarge: "The usage response exceeded 4 MB."
        case .timedOut: "The usage refresh timed out. Your last reading is retained."
        case .invalidSearchFolder: "A CLI folder cannot contain a colon. Enter one folder per line."
        case .missingDataFolder: "Choose an existing aims data folder."
        case .invalidDataFolder: "Choose an absolute folder path, or use ~ for your home directory."
        }
    }
}
