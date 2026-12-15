import Foundation

@testable import MergefsKit

enum Fixture {
    static let drives = """
    {"drives":[{"name":"fast","path":"/srv/fast","total":2000000000000,"used":1200000000000,"free":800000000000},
    {"name":"slow","path":"/srv/safe","total":48000000000000,"used":17000000000000,"free":31000000000000}]}
    """

    static let health = #"{"ok":true,"db":true,"media":"mounted","version":"test"}"#
    static let notMounted = #"{"ok":false,"db":true,"media":"not mounted","version":"test"}"#

    static let settings = """
    {"merged_folder":{"server_path":"/srv/media","mounted":"mounted","smb_address":"smb://server/media",
    "windows_address":"\\\\\\\\server\\\\media","windows_from_smb":true},"storages":[],"token_source":"file",
    "scan_every_seconds":600}
    """

    /// A move running at 62% with one waiting, a finished one to fast and one to safe.
    static func activity(finished: Int64) -> String {
        """
        {"moves":[
        {"id":9,"to":"fast","name":"C0003.MP4","path":"shoot/C0003.MP4","files":1,"bytes":124,"state":"running",
         "done":0,"failed":0,"cancelled":0,"waiting":0,"bytes_done":77,"percent":62.4,"speed":10,"seconds_left":180,
         "created_at":\(finished)},
        {"id":8,"to":"fast","files":3,"bytes":10,"state":"queued","done":0,"failed":0,"cancelled":0,"waiting":3,
         "bytes_done":0,"percent":0,"created_at":\(finished)},
        {"id":7,"to":"fast","name":"C0002.MP4","path":"shoot/C0002.MP4","files":1,"bytes":96,"state":"done","done":1,
         "failed":0,"cancelled":0,"waiting":0,"bytes_done":96,"percent":100,"created_at":\(finished),
         "finished_at":\(finished)},
        {"id":6,"to":"slow","name":"2026-11-20_travel","path":"2026-11-20_travel","files":12,"bytes":210,
         "state":"done","done":12,"failed":0,"cancelled":0,"waiting":0,"bytes_done":210,"percent":100,
         "created_at":\(finished),"finished_at":\(finished)}],
        "background":{"queued":0,"running":0}}
        """
    }

    static let failed = """
    {"moves":[{"id":5,"to":"slow","name":"C0007.MP4","path":"shoot/C0007.MP4","files":1,"bytes":5,"state":"failed",
    "done":0,"failed":1,"cancelled":0,"waiting":0,"bytes_done":0,"percent":100,"error":"No space left on safe storage",
    "failed_path":"shoot/C0007.MP4","created_at":1,"finished_at":2}],"background":{"queued":0,"running":0}}
    """

    static let idle = #"{"moves":[],"background":{"queued":0,"running":0}}"#

    /// A stub that answers like a healthy service.
    static func server(activity: String = idle, health: String = health) throws -> StubServer {
        let s = try StubServer()
        s.on("GET /healthz", json: health)
        s.on("GET /api/v1/drives", json: drives)
        s.on("GET /api/v1/activity", json: activity)
        s.on("GET /api/v1/settings", json: settings)
        return s
    }

    @MainActor
    static func panel(_ s: StubServer, token: String = "t0ken") -> Panel {
        Panel(config: Config(server: s.url.absoluteString, token: token))
    }
}
