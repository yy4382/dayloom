import Foundation
import CryptoKit

struct JournalCard: Codable, Identifiable {
    let id: String
    let logicalDate: String
    let occurredAt: Date
    let cardType: String
    let rawContent: String
    let tags: [String]

    enum CodingKeys: String, CodingKey {
        case id
        case logicalDate = "logical_date"
        case occurredAt = "occurred_at"
        case cardType = "card_type"
        case rawContent = "raw_content"
        case tags
    }
}

private struct ListResponse: Codable {
    let items: [JournalCard]
}

private struct CreateCardRequest: Codable {
    let rawContent: String

    enum CodingKeys: String, CodingKey {
        case rawContent = "raw_content"
    }
}

private struct APIErrorBody: Codable {
    let error: String
}

enum APIClientError: LocalizedError {
    case invalidURL
    case server(Int, String)

    var errorDescription: String? {
        switch self {
        case .invalidURL:
            return "Invalid server URL"
        case .server(let code, let message):
            return "HTTP \(code): \(message)"
        }
    }
}

struct APIClient {
    let baseURL: String
    let token: String
    let session: URLSession

    init(baseURL: String, token: String, session: URLSession = .shared) {
        self.baseURL = baseURL
        self.token = token
        self.session = session
    }

    private var trimmedBase: String {
        baseURL.trimmingCharacters(in: .whitespacesAndNewlines).trimmingCharacters(in: CharacterSet(charactersIn: "/"))
    }

    private static let decoder: JSONDecoder = {
        let d = JSONDecoder()
        d.dateDecodingStrategy = .custom { decoder in
            let container = try decoder.singleValueContainer()
            let str = try container.decode(String.self)
            let isoFrac = ISO8601DateFormatter()
            isoFrac.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
            if let date = isoFrac.date(from: str) { return date }
            let iso = ISO8601DateFormatter()
            iso.formatOptions = [.withInternetDateTime]
            if let date = iso.date(from: str) { return date }
            throw DecodingError.dataCorruptedError(in: container, debugDescription: "Invalid ISO8601 date: \(str)")
        }
        return d
    }()

    private static let encoder: JSONEncoder = {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        encoder.outputFormatting = .sortedKeys
        return encoder
    }()

    func listCards(logicalDate: String? = nil) async throws -> [JournalCard] {
        let path = "/api/v1/journal/cards" + (logicalDate.map { "?logical_date=\($0)" } ?? "")
        let data = try await request(method: "GET", path: path, body: nil)
        return try Self.decoder.decode(ListResponse.self, from: data).items
    }

    func createCard(rawContent: String) async throws -> JournalCard {
        let body = try JSONEncoder().encode(CreateCardRequest(rawContent: rawContent))
        let data = try await request(method: "POST", path: "/api/v1/journal/cards", body: body)
        return try Self.decoder.decode(JournalCard.self, from: data)
    }

    func deleteCard(id: String) async throws {
        _ = try await request(method: "DELETE", path: "/api/v1/journal/cards/\(id)", body: nil)
    }

    private struct TaskListResponse: Decodable {
        let items: [TaskItem]
    }

    private struct TaskUpdateRequest: Encodable {
        let draft: TaskDraft
        let expectedVersion: Int64

        enum CodingKeys: String, CodingKey {
            case expectedVersion = "expected_version"
        }

        func encode(to encoder: Encoder) throws {
            try draft.encode(to: encoder)
            var container = encoder.container(keyedBy: CodingKeys.self)
            try container.encode(expectedVersion, forKey: .expectedVersion)
        }
    }

    private struct TaskStatusRequest: Encodable {
        let status: TaskStatus
        let expectedVersion: Int64

        enum CodingKeys: String, CodingKey {
            case status
            case expectedVersion = "expected_version"
        }
    }

    func listTasks() async throws -> [TaskItem] {
        let data = try await request(method: "GET", path: "/api/v1/tasks", body: nil)
        return try Self.decoder.decode(TaskListResponse.self, from: data).items
    }

    func createTask(_ draft: TaskDraft) async throws -> TaskItem {
        let body = try Self.encoder.encode(draft)
        let fingerprint = SHA256.hash(data: body).map { String(format: "%02x", $0) }.joined()
        let key = "ios-\(draft.creationID)-\(fingerprint)"
        let data = try await request(method: "POST", path: "/api/v1/tasks", body: body,
                                     headers: ["Idempotency-Key": key])
        return try Self.decoder.decode(TaskItem.self, from: data)
    }

    func updateTask(id: String, draft: TaskDraft, expectedVersion: Int64) async throws -> TaskItem {
        let body = try Self.encoder.encode(TaskUpdateRequest(draft: draft, expectedVersion: expectedVersion))
        let data = try await request(method: "PATCH", path: "/api/v1/tasks/\(id)", body: body)
        return try Self.decoder.decode(TaskItem.self, from: data)
    }

    func updateTaskStatus(id: String, status: TaskStatus, expectedVersion: Int64) async throws -> TaskItem {
        let body = try Self.encoder.encode(TaskStatusRequest(status: status, expectedVersion: expectedVersion))
        let data = try await request(method: "PATCH", path: "/api/v1/tasks/\(id)", body: body)
        return try Self.decoder.decode(TaskItem.self, from: data)
    }

    func request(method: String, path: String, body: Data?, headers: [String: String] = [:]) async throws -> Data {
        guard let url = URL(string: trimmedBase + path) else {
            throw APIClientError.invalidURL
        }
        var req = URLRequest(url: url)
        req.httpMethod = method
        req.timeoutInterval = 15
        let tok = token.trimmingCharacters(in: .whitespacesAndNewlines)
        if !tok.isEmpty {
            req.setValue("Bearer \(tok)", forHTTPHeaderField: "Authorization")
        }
        if let body {
            req.httpBody = body
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        for (name, value) in headers { req.setValue(value, forHTTPHeaderField: name) }

        let (data, response) = try await session.data(for: req)
        if let http = response as? HTTPURLResponse, http.statusCode >= 400 {
            if let err = try? JSONDecoder().decode(APIErrorBody.self, from: data) {
                throw APIClientError.server(http.statusCode, err.error)
            }
            let text = String(data: data, encoding: .utf8) ?? ""
            throw APIClientError.server(http.statusCode, text)
        }
        return data
    }
}
