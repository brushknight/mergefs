import Foundation

/// The same wording as the web app: decimal units, "3 min left", "11:41".
public enum Format {
    public static func size(_ bytes: Int64) -> String {
        let units = ["B", "KB", "MB", "GB", "TB", "PB"]
        var v = Double(bytes)
        var i = 0
        while v >= 1000 && i < units.count - 1 {
            v /= 1000
            i += 1
        }
        let n = v >= 100 || v == v.rounded() ? String(Int(v.rounded())) : String(format: "%.1f", v)
        return "\(n) \(units[i])"
    }

    public static func count(_ n: Int, _ one: String) -> String {
        let f = NumberFormatter()
        f.numberStyle = .decimal
        f.locale = Locale(identifier: "en_US")
        return "\(f.string(from: NSNumber(value: n)) ?? String(n)) \(n == 1 ? one : one + "s")"
    }

    public static func timeLeft(_ seconds: Int64) -> String {
        if seconds < 60 { return "\(max(1, seconds)) s left" }
        let min = Int((Double(seconds) / 60).rounded())
        if min < 60 { return "\(min) min left" }
        return "\(min / 60) h \(min % 60) min left"
    }

    /// 11:38 today, else 13 Dec, 11:38.
    public static func when(_ unix: Int64, now: Date = Date(), calendar: Calendar = .current) -> String {
        let d = Date(timeIntervalSince1970: TimeInterval(unix))
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_GB")
        f.calendar = calendar
        f.timeZone = calendar.timeZone
        f.dateFormat = calendar.isDate(d, inSameDayAs: now) ? "HH:mm" : "d MMM, HH:mm"
        return f.string(from: d)
    }
}
