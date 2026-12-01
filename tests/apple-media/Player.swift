import UIKit
import AVFoundation
import CryptoKit

struct ProbeError: LocalizedError {
    let message: String
    init(_ text: String) { message = text }
    var errorDescription: String? { message }
}
func require(_ condition: Bool, _ message: String) throws {
    if !condition { throw ProbeError(message) }
}
final class Tags: NSObject, XMLParserDelegate {
    var textByTag: [String: [String]] = [:]
    var stack: [String] = []
    init(_ data: Data) throws {
        super.init()
        let parser = XMLParser(data: data)
        parser.delegate = self
        guard parser.parse() else { throw ProbeError("Invalid catalog XML") }
    }
    func parser(_ p: XMLParser, didStartElement e: String, namespaceURI: String?, qualifiedName: String?, attributes: [String:String]) {
        stack.append("")
    }
    func parser(_ p: XMLParser, foundCharacters text: String) {
        if !stack.isEmpty { stack[stack.count-1] += text }
    }
    func parser(_ p: XMLParser, didEndElement e: String, namespaceURI: String?, qualifiedName: String?) {
        let key = String(e.split(separator: ":").last ?? "")
        textByTag[key, default: []].append(stack.removeLast())
    }
    func first(_ tag: String) throws -> String {
        guard let value = textByTag[tag]?.first else { throw ProbeError("Missing \(tag)") }
        return value
    }
}
@main
@MainActor
final class PlayerApp: UIResponder, UIApplicationDelegate {
    var window: UIWindow?
    let player = AVPlayer()
    func application(_ app: UIApplication, didFinishLaunchingWithOptions options: [UIApplication.LaunchOptionsKey:Any]? = nil) -> Bool {
        let view = UIViewController()
        let win = UIWindow(frame: UIScreen.main.bounds)
        win.rootViewController = view
        win.makeKeyAndVisible()
        window = win
        let layer = AVPlayerLayer(player: player)
        layer.frame = view.view.bounds
        view.view.layer.addSublayer(layer)
        Task { await collect() }
        return true
    }
    func request(_ req: URLRequest, status: Int = 200) async throws -> Data {
        let (data,response) = try await URLSession.shared.data(for: req)
        try require((response as? HTTPURLResponse)?.statusCode == status, "Expected HTTP \(status) for \(req.url!.path)")
        return data
    }
    func waitUntil(_ predicate: () -> Bool, _ phase: String) async throws {
        let end = Date().addingTimeInterval(25)
        while !predicate() {
            if let err = player.currentItem?.error { throw err }
            if Date() >= end { throw ProbeError("Timed out at \(phase)") }
            try await Task.sleep(nanoseconds: 70_000_000)
        }
    }
    func collect() async {
        let title = "차즘 & media.mp4"
        var result: [String:Any] = ["passed":false,"platform":"tvOS Simulator","system":UIDevice.current.systemVersion,"client":"AVPlayer"]
        do {
            let base = URL(string:"http://127.0.0.1:17610")!
            let desc = try Tags(await request(URLRequest(url:base.appendingPathComponent("description.xml"))))
            let service = try desc.first("friendlyName")
            try require(service == "차즘 NAS 미디어", "Unexpected media service")
            let control = try desc.first("controlURL")
            guard let catalogURL = URL(string:control,relativeTo:base) else { throw ProbeError("Bad control URL") }
            var browse = URLRequest(url:catalogURL.absoluteURL)
            browse.httpMethod = "POST"
            browse.setValue("text/xml; charset=utf-8",forHTTPHeaderField:"Content-Type")
            browse.setValue("\"urn:schemas-upnp-org:service:ContentDirectory:1#Browse\"",forHTTPHeaderField:"SOAPACTION")
            browse.httpBody = Data("""
            <s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Browse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><ObjectID>0</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag><Filter>*</Filter><StartingIndex>0</StartingIndex><RequestedCount>10</RequestedCount><SortCriteria/></u:Browse></s:Body></s:Envelope>
            """.utf8)
            let response = try Tags(await request(browse))
            let didl = try Tags(Data(response.first("Result").utf8))
            try require(try didl.first("title") == title, "Media title mismatch")
            guard let url = URL(string:try didl.first("res")),url.host == base.host else { throw ProbeError("Bad stream URL") }
            let file = try await request(URLRequest(url:url))
            var range = URLRequest(url:url)
            range.setValue("bytes=20-83",forHTTPHeaderField:"Range")
            let chunk = try await request(range,status:206)
            try require(file.count > 1024 && chunk == file.subdata(in:20..<84), "Range data mismatch")
            result["service"] = service
            result["catalogTitle"] = title
            result["httpRange"] = 206
            result["videoSHA256"] = SHA256.hash(data:file).map { String(format:"%02x",$0) }.joined()
            let asset = AVURLAsset(url:url)
            let duration = try await asset.load(.duration).seconds
            let videos = try await asset.loadTracks(withMediaType:.video)
            let audios = try await asset.loadTracks(withMediaType:.audio)
            try require(duration >= 5.9 && !videos.isEmpty && !audios.isEmpty,"Video/audio tracks or duration missing")
            let generator = AVAssetImageGenerator(asset:asset)
            let frame = try generator.copyCGImage(at:CMTime(seconds:1.0,preferredTimescale:600),actualTime:nil)
            try require(frame.width == 320 && frame.height == 180, "Failed to decode expected video frame")
            result["frame"] = [frame.width,frame.height]
            result["audioTracks"] = audios.count
            result["duration"] = duration
            player.replaceCurrentItem(with:AVPlayerItem(asset:asset))
            player.isMuted = true
            player.play()
            try await waitUntil({ self.player.currentTime().seconds >= 0.55 }, "initial playback")
            result["beforeSeek"] = player.currentTime().seconds
            let sought: Bool = await withCheckedContinuation { continuation in
                self.player.seek(to:CMTime(seconds:3.0,preferredTimescale:600),toleranceBefore:.zero,toleranceAfter:.zero,completionHandler:{ continuation.resume(returning:$0) })
            }
            try require(sought,"Seek failed")
            result["seekTarget"] = 3.0
            player.play()
            try await waitUntil({ self.player.currentTime().seconds >= duration - 0.15 }, "playback after seek")
            result["playedTo"] = player.currentTime().seconds
            result["passed"] = true
        } catch { result["error"] = error.localizedDescription }
        player.pause()
        let folder = FileManager.default.urls(for:.cachesDirectory,in:.userDomainMask)[0]
        do {
            try FileManager.default.createDirectory(at:folder,withIntermediateDirectories:true)
            try JSONSerialization.data(withJSONObject:result,options:[.sortedKeys]).write(to:folder.appendingPathComponent("media-result.json"),options:.atomic)
        } catch { NSLog("Writing playback evidence failed: %@",error.localizedDescription) }
    }
}
