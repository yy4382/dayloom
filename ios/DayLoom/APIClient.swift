import Foundation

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

    func listCards() async throws -> [JournalCard] {
        let data = try await request(method: "GET", path: "/api/v1/journal/cards", body: nil)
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

    private func request(method: String, path: String, body: Data?) async throws -> Data {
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

        let (data, response) = try await URLSession.shared.data(for: req)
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
