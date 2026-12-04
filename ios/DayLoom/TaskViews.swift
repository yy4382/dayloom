import SwiftUI

struct TaskSavedView: Codable, Identifiable {
    struct Query: Codable {
        var statuses: [TaskStatus]
        var parentID: String?
        var availableOnly: Bool

        enum CodingKeys: String, CodingKey {
            case statuses, parentID = "parent_id", availableOnly = "available_only"
        }
    }

    var id: String
    var name: String
    var query: Query

    enum CodingKeys: String, CodingKey {
        case id, name, query = "query_spec"
    }
}

private struct TaskViewCollection: Decodable {
    let items: [TaskSavedView]
    let todayViewID: String
    enum CodingKeys: String, CodingKey {
        case items, todayViewID = "today_view_id"
    }
}

@MainActor
final class SavedTaskViews: ObservableObject {
    @Published private(set) var entries: [TaskSavedView] = []
    @Published private(set) var todayViewID = ""
    @Published private(set) var hasLoaded = false
    @Published private(set) var errorMessage: String?

    // A nil client belongs to an isolated preview. The app supplies its configured client.
    private let client: APIClient?
    private var generation = 0

    init(client: APIClient?) {
        self.client = client
    }

    func load() async throws {
        generation += 1
        let version = generation
        do {
            if let client {
                let data = try await client.request(method: "GET", path: "/api/v1/tasks/views", body: nil)
                guard version == generation else { return }
                let result = try JSONDecoder().decode(TaskViewCollection.self, from: data)
                entries = result.items
                todayViewID = result.todayViewID
            }
            hasLoaded = true
            errorMessage = nil
        } catch {
            if version == generation { errorMessage = error.localizedDescription }
            throw error
        }
    }

    func items(for id: String, from tasks: [TaskItem], logicalDate: String) -> [TaskItem] {
        guard let query = entries.first(where: { $0.id == id })?.query else { return [] }
        return tasks.filter { task in
            (query.statuses.isEmpty || query.statuses.contains(task.status)) &&
            (query.parentID.map { task.parentIDs.contains($0) } ?? true) &&
            (!query.availableOnly || (task.scheduledDate ?? "") <= logicalDate)
        }
    }

    func save(_ draft: TaskSavedView) async throws {
        var view = draft
        let isNew = view.id.isEmpty
        if let client {
            let path = "/api/v1/tasks/views" + (isNew ? "" : "/\(view.id)")
            let data = try await client.request(method: isNew ? "POST" : "PATCH", path: path,
                                                body: JSONEncoder().encode(view))
            view = try JSONDecoder().decode(TaskSavedView.self, from: data)
        } else if isNew {
            view.id = UUID().uuidString
        }
        generation += 1
        if let index = entries.firstIndex(where: { $0.id == view.id }) { entries[index] = view }
        else { entries.append(view) }
    }

    func remove(_ view: TaskSavedView) async throws {
        if let client {
            _ = try await client.request(method: "DELETE", path: "/api/v1/tasks/views/\(view.id)", body: nil)
        }
        generation += 1
        entries.removeAll { $0.id == view.id }
    }

    func selectForToday(_ id: String) async throws {
        if let client {
            _ = try await client.request(method: "PUT", path: "/api/v1/preferences/today/task-view",
                                         body: JSONEncoder().encode(["id": id]))
        }
        generation += 1
        todayViewID = id
    }
}

struct TaskViewsEditor: View {
    @ObservedObject var views: SavedTaskViews
    var projects: [TaskItem]
    @Environment(\.dismiss) private var dismiss
    @State private var draft: TaskSavedView?
    @State private var deleting: TaskSavedView?
    @State private var error: String?
    @State private var busy = false

    var body: some View {
        NavigationStack {
            List {
                Section("我的清单") {
                    ForEach(views.entries) { entry in
                        Button(entry.name) { draft = entry }
                            .swipeActions {
                                Button("删除", role: .destructive) { deleting = entry }
                            }
                    }
                    Button { draft = TaskSavedView(id: "", name: "", query: .init(statuses: [.next], availableOnly: false)) }
                    label: { Label("新建清单", systemImage: "plus") }
                }
                Section("Today 显示的清单") {
                    Button { select("") } label: { choice("下一步", selected: views.todayViewID.isEmpty) }
                    ForEach(views.entries) { view in
                        Button { select(view.id) } label: { choice(view.name, selected: view.id == views.todayViewID) }
                    }
                }
                if let error { Text(error).foregroundStyle(.red) }
            }
            .disabled(busy)
            .navigationTitle("管理清单")
            .toolbar { Button("完成") { dismiss() } }
            .sheet(item: $draft) { view in TaskViewForm(views: views, projects: projects, draft: view) }
            .confirmationDialog("删除这个清单？任务会保留。", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } })) {
                if let deleting {
                    Button("删除清单", role: .destructive) { perform { try await views.remove(deleting) } }
                }
            }
        }
    }

    private func choice(_ title: String, selected: Bool) -> some View {
        HStack { Text(title); Spacer(); if selected { Image(systemName: "checkmark") } }
            .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private func select(_ id: String) { perform { try await views.selectForToday(id) } }

    private func perform(_ action: @escaping () async throws -> Void) {
        busy = true
        Task {
            defer { busy = false }
            do { try await action(); error = nil } catch { self.error = error.localizedDescription }
        }
    }
}

private struct TaskViewForm: View {
    @ObservedObject var views: SavedTaskViews
    var projects: [TaskItem]
    @State var draft: TaskSavedView
    @State private var saving = false
    @State private var error: String?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            Form {
                TextField("清单名称", text: $draft.name)
                Section("包含的状态") {
                    ForEach(TaskStatus.allCases, id: \.self) { status in
                        Toggle(status.title, isOn: Binding(get: { draft.query.statuses.contains(status) }, set: { selected in
                            draft.query.statuses.removeAll { $0 == status }
                            if selected { draft.query.statuses.append(status) }
                        }))
                    }
                }
                Section {
                    Picker("所属项目", selection: $draft.query.parentID) {
                        Text("所有项目").tag(nil as String?)
                        ForEach(projects) { Text($0.title).tag(Optional($0.id)) }
                    }
                    Toggle("隐藏未来计划", isOn: $draft.query.availableOnly)
                } footer: { Text("未选状态时包含所有状态。") }
                if let error { Text(error).foregroundStyle(.red) }
            }
            .disabled(saving)
            .navigationTitle(draft.id.isEmpty ? "新建清单" : "编辑清单")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() }.disabled(saving) }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        saving = true
                        Task {
                            defer { saving = false }
                            do { try await views.save(draft); dismiss() } catch { self.error = error.localizedDescription }
                        }
                    }.disabled(saving || draft.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
            .interactiveDismissDisabled(saving)
        }
    }
}
