import Foundation
import ImageIO
import CoreGraphics
import Vision
import UniformTypeIdentifiers
import AppKit

func send(_ value: Any) {
    if let data = try? JSONSerialization.data(withJSONObject: value, options: [.sortedKeys]), let s = String(data: data, encoding: .utf8) { print(s); fflush(stdout) }
}
func source(_ path: String) throws -> CGImageSource {
    guard let s = CGImageSourceCreateWithURL(URL(fileURLWithPath: path) as CFURL, nil) else { throw NSError(domain: "Cannot read image", code: 1) }
    return s
}
func preview(_ path: String, _ size: Int) throws -> CGImage {
    let s = try source(path)
    let opts: [CFString: Any] = [kCGImageSourceCreateThumbnailFromImageAlways: true, kCGImageSourceThumbnailMaxPixelSize: size, kCGImageSourceCreateThumbnailWithTransform: true, kCGImageSourceShouldCacheImmediately: true]
    guard let image = CGImageSourceCreateThumbnailAtIndex(s, 0, opts as CFDictionary) else { throw NSError(domain: "RAW preview unavailable", code: 2) }
    return image
}
func metadata(_ path: String) -> [String: Any] {
    var r: [String: Any] = ["path": path]
    do {
        let s = try source(path)
        let p = CGImageSourceCopyPropertiesAtIndex(s, 0, nil) as? [String: Any] ?? [:]
        let ex = p[kCGImagePropertyExifDictionary as String] as? [String: Any] ?? [:]
        let ti = p[kCGImagePropertyTIFFDictionary as String] as? [String: Any] ?? [:]
        var capture: [String: Double] = [:]
        func add(_ name: String, _ value: Any?) {
            if let number = value as? NSNumber, number.doubleValue.isFinite {
                capture[name] = number.doubleValue
            }
        }
        let iso = ex[kCGImagePropertyExifISOSpeedRatings as String]
        add("iso", (iso as? [NSNumber])?.first ?? iso)
        add("aperture", ex[kCGImagePropertyExifFNumber as String])
        add("seconds", ex[kCGImagePropertyExifExposureTime as String])
        add("bias", ex[kCGImagePropertyExifExposureBiasValue as String])
        add("focalLength", ex[kCGImagePropertyExifFocalLength as String])
        add("program", ex[kCGImagePropertyExifExposureProgram as String])
        add("metering", ex[kCGImagePropertyExifMeteringMode as String])
        add("flash", ex[kCGImagePropertyExifFlash as String])
        if !capture.isEmpty { r["capture"] = capture }
        r["date"] = ex[kCGImagePropertyExifDateTimeOriginal as String] ?? ti[kCGImagePropertyTIFFDateTime as String] ?? ""
        r["subsecond"] = ex[kCGImagePropertyExifSubsecTimeOriginal as String] ?? ""
        r["model"] = ti[kCGImagePropertyTIFFModel as String] ?? ""
        r["width"] = p[kCGImagePropertyPixelWidth as String] ?? 0
        r["height"] = p[kCGImagePropertyPixelHeight as String] ?? 0
    } catch { r["error"] = error.localizedDescription }
    return r
}
// Equal-sized subject crops make these relative edge-energy scores more comparable.
func focus(_ image: CGImage, _ rect: CGRect) -> Double {
    let bounds = CGRect(x: 0, y: 0, width: image.width, height: image.height)
    let area = CGRect(x: rect.minX * bounds.width, y: rect.minY * bounds.height, width: rect.width * bounds.width, height: rect.height * bounds.height).intersection(bounds).integral
    guard let crop = image.cropping(to: area), crop.width > 4, crop.height > 4 else { return 0 }
    let w = 320, h = max(8, min(640, Int(Double(crop.height) / Double(crop.width) * 320)))
    var pixels = [UInt8](repeating: 0, count: w * h)
    let ok = pixels.withUnsafeMutableBytes { b -> Bool in
        guard let ctx = CGContext(data: b.baseAddress, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w, space: CGColorSpaceCreateDeviceGray(), bitmapInfo: CGImageAlphaInfo.none.rawValue) else { return false }
        ctx.interpolationQuality = .high
        ctx.draw(crop, in: CGRect(x: 0, y: 0, width: w, height: h))
        return true
    }
    if !ok { return 0 }
    var energy = 0.0
    // Sobel gradients: less noise-sensitive than a raw Laplacian.
    for y in 1..<(h-1) { for x in 1..<(w-1) {
        let i = y*w+x
        let gx = -Double(pixels[i-w-1]) + Double(pixels[i-w+1]) - 2*Double(pixels[i-1]) + 2*Double(pixels[i+1]) - Double(pixels[i+w-1]) + Double(pixels[i+w+1])
        let gy = -Double(pixels[i-w-1]) - 2*Double(pixels[i-w]) - Double(pixels[i-w+1]) + Double(pixels[i+w-1]) + 2*Double(pixels[i+w]) + Double(pixels[i+w+1])
        energy += gx*gx + gy*gy
    }}
    return energy / Double((w-2)*(h-2))
}
do {
    let args = CommandLine.arguments
    guard args.count >= 2 else { exit(2) }
    switch args[1] {
    case "trash":
        let input = FileHandle.standardInput.readDataToEndOfFile()
        guard let paths = try JSONSerialization.jsonObject(with: input) as? [String] else { throw NSError(domain: "Invalid trash request", code: 3) }
        var moves = [[String: String]]()
        do {
            for path in paths {
                var result: NSURL?
                try FileManager.default.trashItem(at: URL(fileURLWithPath: path), resultingItemURL: &result)
                guard let result else { throw NSError(domain: "Trash destination unavailable", code: 4) }
                moves.append(["from": path, "to": result.path!])
            }
            send(moves)
        } catch {
            var rollbackErrors = [String]()
            for move in moves.reversed() {
                do { try FileManager.default.moveItem(atPath: move["to"]!, toPath: move["from"]!) }
                catch { rollbackErrors.append(error.localizedDescription) }
            }
            if !rollbackErrors.isEmpty { fputs("Trash rollback: \(rollbackErrors.joined(separator: "; "))\n", stderr) }
            throw error
        }
    case "choose-folder":
        let app = NSApplication.shared
        app.setActivationPolicy(.accessory)
        let panel = NSOpenPanel()
        panel.title = "Open photo folder"
        panel.message = "Choose the folder of photographs to review."
        panel.prompt = "Open folder"
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        panel.canCreateDirectories = false
        if args.count > 2 && !args[2].isEmpty {
            panel.directoryURL = URL(fileURLWithPath: args[2], isDirectory: true)
        }
        app.activate(ignoringOtherApps: true)
        if panel.runModal() == .OK, let url = panel.url {
            send(["folder": url.path, "cancelled": false])
        } else {
            send(["folder": "", "cancelled": true])
        }
    case "metadata":
        while let path = readLine() { autoreleasepool { send(metadata(path)) } }
    case "preview":
        let image = try preview(args[2], Int(args[4]) ?? 1600)
        guard let dest = CGImageDestinationCreateWithURL(URL(fileURLWithPath: args[3]) as CFURL, UTType.jpeg.identifier as CFString, 1, nil) else { exit(2) }
        CGImageDestinationAddImage(dest, image, [kCGImageDestinationLossyCompressionQuality: (Int(args[4]) ?? 1600) > 3000 ? 0.97 : 0.9] as CFDictionary)
        guard CGImageDestinationFinalize(dest) else { exit(2) }
    case "analyze":
        let image = try preview(args[2], 2200)
        var rect = CGRect(x: 0.2, y: 0.15, width: 0.6, height: 0.7)
        var mode = "center fallback", confidence: Float = 0
        if args.count == 7 {
            rect = CGRect(x: Double(args[3]) ?? 0, y: Double(args[4]) ?? 0, width: Double(args[5]) ?? 1, height: Double(args[6]) ?? 1)
            mode = "manual region"; confidence = 1
        } else {
            let request = VNDetectHumanRectanglesRequest()
            request.upperBodyOnly = false
            try VNImageRequestHandler(cgImage: image).perform([request])
            let subjects = request.results ?? []
            let best = subjects.max { a, b in
                func weight(_ o: VNHumanObservation) -> Double {
                    let r = o.boundingBox
                    let dx = r.midX - 0.5, dy = r.midY - 0.5
                    return r.width*r.height * Double(o.confidence) / (1 + dx*dx + dy*dy)
                }
                return weight(a) < weight(b)
            }
            if let person = best {
                let b = person.boundingBox
                rect = CGRect(x: b.minX, y: 1-b.maxY, width: b.width, height: b.height)
                mode = subjects.count > 1 ? "person (multiple detected)" : "person"
                confidence = person.confidence
            }
        }
        rect = rect.intersection(CGRect(x: 0, y: 0, width: 1, height: 1))
        let clipped = rect.minX < 0.015 || rect.minY < 0.015 || rect.maxX > 0.985 || rect.maxY > 0.985
        // Avoid the subject silhouette and sharp background around its box.
        let inner = rect.insetBy(dx: rect.width*0.12, dy: rect.height*0.12)
        send(["sharpness": focus(image, inner), "region": [rect.minX, rect.minY, rect.width, rect.height], "subject": mode, "confidence": confidence, "edgeTouch": clipped])
    default: exit(2)
    }
} catch {
    fputs("\(error)\n", stderr)
    exit(1)
}
