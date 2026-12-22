import Testing

@testable import UsageCore

@Test func quotesEveryQuoteForTheShell() {
    #expect(Shell.quote("/src/it's $(x)") == #"'/src/it'\''s $(x)'"#)
    let marked = Shell.quote("'\u{0301};id;'\u{0301}")
    #expect(marked.unicodeScalars.elementsEqual("''\\''\u{0301};id;'\\''\u{0301}'".unicodeScalars))
}

@Test func findsWhatATerminalActsOn() {
    for value in ["a\nb", "a\rb", "a\u{1B}[201~", "a\u{85}", "a\u{2028}", "a\u{7F}"] { #expect(Shell.hasControls(value)) }
    for value in ["/src/web", "/src/çalışma alanı", "/src/👩‍💻", ""] { #expect(!Shell.hasControls(value)) }
}
