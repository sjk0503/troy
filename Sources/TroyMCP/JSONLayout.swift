import Foundation

/// Where things are in a JSON text, so that one member or element can be added or taken out
/// while every other character stays exactly as it was.
///
/// A settings file that is parsed and written back loses its layout and the order of its keys,
/// and other tools keep their own entries next to Troy's. An edit made here changes only the
/// characters it adds or removes.
///
/// It reads valid JSON only: callers parse the text first, and parse the result again to see
/// that it says what they meant. It works on UTF-8 bytes, because every character that
/// structures JSON is ASCII and no byte of a longer character looks like one.
struct JSONLayout {
    let bytes: [UInt8]

    init(_ text: String) { bytes = Array(text.utf8) }

    struct Member {
        var key: String
        /// From the opening quote of the key to the end of the value.
        var whole: Range<Int>
        var value: Range<Int>
    }

    struct ObjectSpan {
        var open: Int
        var close: Int
        var members: [Member]

        func value(_ key: String) -> Range<Int>? { members.first { $0.key == key }?.value }
    }

    struct ArraySpan {
        var open: Int
        var close: Int
        var elements: [Range<Int>]
    }

    private static let quote = UInt8(ascii: "\"")
    private static let space: Set<UInt8> = [0x20, 0x09, 0x0A, 0x0D]

    private func skipSpace(_ index: Int) -> Int {
        var i = index
        while i < bytes.count, JSONLayout.space.contains(bytes[i]) { i += 1 }
        return i
    }

    /// Where the document's value starts: after white space and a byte order mark.
    var root: Int {
        let start = bytes.starts(with: [0xEF, 0xBB, 0xBF]) ? 3 : 0
        return skipSpace(start)
    }

    /// The index after the string that starts at `index`.
    private func endOfString(_ index: Int) -> Int? {
        guard index < bytes.count, bytes[index] == JSONLayout.quote else { return nil }
        var i = index + 1
        while i < bytes.count {
            if bytes[i] == UInt8(ascii: "\\") {
                i += 2
            } else if bytes[i] == JSONLayout.quote {
                return i + 1
            } else {
                i += 1
            }
        }
        return nil
    }

    /// The index after the value that starts at `index`.
    private func endOfValue(_ index: Int) -> Int? {
        guard index < bytes.count else { return nil }
        switch bytes[index] {
        case JSONLayout.quote: return endOfString(index)
        case UInt8(ascii: "{"): return object(at: index).map { $0.close + 1 }
        case UInt8(ascii: "["): return array(at: index).map { $0.close + 1 }
        default:
            // A number, true, false or null runs up to the next comma, bracket or white space.
            var i = index
            while i < bytes.count, !JSONLayout.space.contains(bytes[i]), !",]}".utf8.contains(bytes[i]) { i += 1 }
            return i > index ? i : nil
        }
    }

    /// The key a string literal spells, with its escapes resolved.
    private func string(_ range: Range<Int>) -> String? {
        let data = Data([UInt8(ascii: "[")] + bytes[range] + [UInt8(ascii: "]")])
        return (try? JSONSerialization.jsonObject(with: data) as? [String])?.first
    }

    func object(at index: Int) -> ObjectSpan? {
        guard index < bytes.count, bytes[index] == UInt8(ascii: "{") else { return nil }
        var members: [Member] = []
        var i = skipSpace(index + 1)
        if i < bytes.count, bytes[i] == UInt8(ascii: "}") { return ObjectSpan(open: index, close: i, members: []) }
        while true {
            guard let keyEnd = endOfString(i), let key = string(i..<keyEnd) else { return nil }
            let colon = skipSpace(keyEnd)
            guard colon < bytes.count, bytes[colon] == UInt8(ascii: ":") else { return nil }
            let valueStart = skipSpace(colon + 1)
            guard let valueEnd = endOfValue(valueStart) else { return nil }
            members.append(Member(key: key, whole: i..<valueEnd, value: valueStart..<valueEnd))
            let next = skipSpace(valueEnd)
            guard next < bytes.count else { return nil }
            if bytes[next] == UInt8(ascii: "}") { return ObjectSpan(open: index, close: next, members: members) }
            guard bytes[next] == UInt8(ascii: ",") else { return nil }
            i = skipSpace(next + 1)
        }
    }

    func array(at index: Int) -> ArraySpan? {
        guard index < bytes.count, bytes[index] == UInt8(ascii: "[") else { return nil }
        var elements: [Range<Int>] = []
        var i = skipSpace(index + 1)
        if i < bytes.count, bytes[i] == UInt8(ascii: "]") { return ArraySpan(open: index, close: i, elements: []) }
        while true {
            guard let end = endOfValue(i) else { return nil }
            elements.append(i..<end)
            let next = skipSpace(end)
            guard next < bytes.count else { return nil }
            if bytes[next] == UInt8(ascii: "]") { return ArraySpan(open: index, close: next, elements: elements) }
            guard bytes[next] == UInt8(ascii: ",") else { return nil }
            i = skipSpace(next + 1)
        }
    }

    /// Whether a table anywhere in the document writes a key twice, or a part of it cannot be
    /// read. Parsers do not agree on which of two equal keys counts, so such a text cannot be
    /// edited by what one parser says it means: the client may read something else.
    var repeatsAKey: Bool { repeats(at: root) }

    private func repeats(at index: Int) -> Bool {
        guard index < bytes.count else { return true }
        if bytes[index] == UInt8(ascii: "{") {
            guard let object = object(at: index) else { return true }
            if Set(object.members.map(\.key)).count != object.members.count { return true }
            return object.members.contains { repeats(at: $0.value.lowerBound) }
        }
        if bytes[index] == UInt8(ascii: "[") {
            guard let array = array(at: index) else { return true }
            return array.elements.contains { repeats(at: $0.lowerBound) }
        }
        return false
    }

    // MARK: Edits

    /// The text with the characters in `range` replaced, for a value whose place is known.
    func replacing(_ range: Range<Int>, with text: String) -> String {
        String(decoding: bytes[..<range.lowerBound] + Array(text.utf8) + bytes[range.upperBound...], as: UTF8.self)
    }

    /// The white space a line starts with, when nothing else comes before `index` on that line.
    private func lead(before index: Int) -> String? {
        var start = index
        while start > 0, bytes[start - 1] != 0x0A { start -= 1 }
        let run = bytes[start..<index]
        return run.allSatisfy({ $0 == 0x20 || $0 == 0x09 }) ? String(decoding: run, as: UTF8.self) : nil
    }

    /// `item` after the last thing in a list or a table, laid out like that last thing: on a
    /// line of its own with the same indentation, or on the same line.
    private func appending(_ item: String, after last: Range<Int>?, open: Int, close: Int) -> String {
        guard let last else {
            // Empty: on a line of its own when the text has lines at all, one step in from the
            // line the bracket is on.
            guard bytes.contains(0x0A), let outer = lead(before: firstOnLine(open)) else {
                return replacing(open + 1..<close, with: item)
            }
            return replacing(open + 1..<close, with: "\n\(outer)  \(item)\n\(outer)")
        }
        if let indent = lead(before: last.lowerBound) {
            return replacing(last.upperBound..<last.upperBound, with: ",\n\(indent)\(item)")
        }
        return replacing(last.upperBound..<last.upperBound, with: ", \(item)")
    }

    /// The first character that is not white space on the line of `index`.
    private func firstOnLine(_ index: Int) -> Int {
        var start = index
        while start > 0, bytes[start - 1] != 0x0A { start -= 1 }
        while start < index, bytes[start] == 0x20 || bytes[start] == 0x09 { start += 1 }
        return start
    }

    /// The text with `element` as the new last element of `array`.
    func appending(element: String, to array: ArraySpan) -> String {
        appending(element, after: array.elements.last, open: array.open, close: array.close)
    }

    /// The text with `"key": value` as the new last member of `object`.
    func appending(member key: String, value: String, to object: ObjectSpan) -> String {
        appending("\(JSON.string(key).text): \(value)", after: object.members.last?.whole, open: object.open, close: object.close)
    }

    /// The text without the element at `position` of `array`, and without the comma that went with it.
    func removing(element position: Int, from array: ArraySpan) -> String {
        let elements = array.elements
        if elements.count == 1 { return replacing(array.open + 1..<array.close, with: "") }
        if position > 0 { return replacing(elements[position - 1].upperBound..<elements[position].upperBound, with: "") }
        return replacing(elements[0].lowerBound..<elements[1].lowerBound, with: "")
    }
}
