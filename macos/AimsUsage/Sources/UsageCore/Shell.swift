/// Text to run in or paste into a POSIX shell.
public enum Shell {
    /// value in single quotes. It goes by scalars: a quote before a combining mark is part of another character.
    public static func quote(_ value: String) -> String {
        "'" + value.unicodeScalars.map { $0 == "'" ? #"'\''"# : String($0) }.joined() + "'"
    }

    /// Whether value holds a control character or line break, which a terminal acts on when it is pasted.
    static func hasControls(_ value: String) -> Bool {
        value.unicodeScalars.contains { [.control, .lineSeparator, .paragraphSeparator].contains($0.properties.generalCategory) }
    }
}
