import SwiftUI

struct TaskRelatedRecord: Identifiable {
    let id: String
    let title: String
    let moduleName: String
    let destination: URL
}

@MainActor
protocol TaskRelatedContent {
    func records(for taskID: String) async throws -> [TaskRelatedRecord]
}

private struct TaskRelatedContentKey: EnvironmentKey {
    static let defaultValue: (any TaskRelatedContent)? = nil
}

extension EnvironmentValues {
    var taskRelatedContent: (any TaskRelatedContent)? {
        get { self[TaskRelatedContentKey.self] }
        set { self[TaskRelatedContentKey.self] = newValue }
    }
}

struct TaskRelatedPanel: View {
    let taskID: String
    @Environment(\.taskRelatedContent) private var provider
    @State private var records: [TaskRelatedRecord] = []
    @State private var isLoading = false
    @State private var errorMessage: String?

    var body: some View {
        Group {
            if provider != nil {
                if isLoading {
                    ProgressView("正在读取关联记录…").font(.caption).padding(.vertical, 8)
                } else if let errorMessage {
                    TasksErrorBanner(message: "关联记录暂时不可用。\n\(errorMessage)", retry: { Task { await load() } })
                } else if !records.isEmpty {
                    VStack(alignment: .leading, spacing: 12) {
                        Text("关联记录").font(.subheadline.weight(.semibold)).foregroundStyle(.secondary)
                        ForEach(records) { record in
                            Link(destination: record.destination) {
                                HStack(alignment: .top, spacing: 10) {
                                    Image(systemName: "link").foregroundStyle(TasksStyle.accent)
                                    VStack(alignment: .leading, spacing: 5) {
                                        Text(record.title).font(.subheadline).foregroundStyle(.primary)
                                        Text(record.moduleName).font(.caption).foregroundStyle(.secondary)
                                    }
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    Image(systemName: "arrow.up.right").font(.caption).foregroundStyle(.secondary)
                                }
                                .padding(.vertical, 8)
                            }
                            .accessibilityLabel("打开\(record.moduleName)记录，\(record.title)")
                        }
                    }
                    .padding(.vertical, 10)
                }
            }
        }
        .task(id: taskID) { await load() }
    }

    private func load() async {
        guard let provider else { return }
        isLoading = true
        defer { isLoading = false }
        do {
            records = try await provider.records(for: taskID)
            errorMessage = nil
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}
