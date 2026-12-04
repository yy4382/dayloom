import Foundation
import Combine

enum TaskLifecycle: String, Codable, CaseIterable, Hashable {
    case finite, ongoing
}

enum TaskStatus: String, Codable, CaseIterable, Hashable {
    case inbox, todo, next, waiting, someday, done, canceled, active, archived

    var isFinished: Bool {
        self == .done || self == .canceled || self == .archived
    }

    var lifecycle: TaskLifecycle {
        self == .active || self == .archived ? .ongoing : .finite
    }
}

struct TaskItem: Codable, Identifiable, Equatable {
    let id: String
    var title: String
    var description: String
    var lifecycle: TaskLifecycle
    var status: TaskStatus
    var priority: Int
    var scheduledDate: String?
    var dueAt: Date?
    var completedAt: Date?
    var tags: [String]
    var refIDs: [String]
    var parentIDs: [String]
    var createdAt: Date
    var updatedAt: Date
    var version: Int64

    var canComplete: Bool {
        lifecycle == .finite && !status.isFinished
    }

    enum CodingKeys: String, CodingKey {
        case id, title, description, lifecycle, status, priority, tags, version
        case scheduledDate = "scheduled_date"
        case dueAt = "due_at"
        case completedAt = "completed_at"
        case refIDs = "ref_ids"
        case parentIDs = "parent_ids"
        case createdAt = "created_at"
        case updatedAt = "updated_at"
    }
}

struct TaskDraft: Encodable {
    let creationID = UUID().uuidString.lowercased()
    var title = ""
    var description = ""
    var lifecycle: TaskLifecycle = .finite
    var status: TaskStatus = .inbox
    var priority = 0
    var scheduledDate: String?
    var dueAt: Date?
    var tags: [String] = []
    var refIDs: [String] = []
    var parentIDs: [String] = []

    init(task: TaskItem? = nil) {
        guard let task else { return }
        title = task.title
        description = task.description
        lifecycle = task.lifecycle
        status = task.status
        priority = task.priority
        scheduledDate = task.scheduledDate
        dueAt = task.dueAt
        tags = task.tags
        refIDs = task.refIDs
        parentIDs = task.parentIDs
    }

    enum CodingKeys: String, CodingKey {
        case title, description, lifecycle, status, priority, tags
        case scheduledDate = "scheduled_date"
        case dueAt = "due_at"
        case refIDs = "ref_ids"
        case parentIDs = "parent_ids"
    }

    func encode(to encoder: Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encode(title, forKey: .title)
        try container.encode(description, forKey: .description)
        try container.encode(lifecycle, forKey: .lifecycle)
        try container.encode(status, forKey: .status)
        try container.encode(priority, forKey: .priority)
        try container.encode(tags, forKey: .tags)
        try container.encode(refIDs, forKey: .refIDs)
        try container.encode(parentIDs, forKey: .parentIDs)
        if let scheduledDate {
            try container.encode(scheduledDate, forKey: .scheduledDate)
        } else {
            try container.encodeNil(forKey: .scheduledDate)
        }
        if let dueAt {
            try container.encode(dueAt, forKey: .dueAt)
        } else {
            try container.encodeNil(forKey: .dueAt)
        }
    }

    func validated() throws -> TaskDraft {
        var draft = self
        draft.title = title.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !draft.title.isEmpty else { throw TasksError.emptyTitle }
        guard status.lifecycle == lifecycle else { throw TasksError.invalidStatus }
        guard (0...3).contains(priority) else { throw TasksError.invalidPriority }
        if let scheduledDate, !TaskDate.isValidDay(scheduledDate) {
            throw TasksError.invalidScheduledDate
        }
        if draft.status == .inbox && draft.scheduledDate != nil {
            draft.status = .todo
        }
        draft.parentIDs = Array(Set(parentIDs)).sorted()
        return draft
    }
}

enum TaskList: Hashable {
    case next, inbox, scheduled, projects
    case status(TaskStatus)
    case project(String)
    case saved(String)
}

struct TaskCompletionUndo: Equatable {
    let taskID: String
    let title: String
    let previousStatus: TaskStatus
    let completedVersion: Int64
}

enum TasksError: LocalizedError {
    case emptyTitle, invalidStatus, invalidPriority, invalidScheduledDate
    case missingTask, staleTask, cycle, unavailable

    var errorDescription: String? {
        switch self {
        case .emptyTitle: return "请填写任务标题。"
        case .invalidStatus: return "任务状态与类型不匹配。"
        case .invalidPriority: return "优先级应在 0 到 3 之间。"
        case .invalidScheduledDate: return "请选择有效的计划日期。"
        case .missingTask: return "任务已不存在，请刷新清单。"
        case .staleTask: return "任务已在别处更新，请刷新后重试。"
        case .cycle: return "任务不能放到自身或自己的子任务中。"
        case .unavailable: return "请先在设置中连接服务器。"
        }
    }
}

enum TaskDate {
    static func isValidDay(_ value: String) -> Bool {
        guard value.utf8.count == 10,
              value.utf8.enumerated().allSatisfy({ index, byte in
                  index == 4 || index == 7 ? byte == 45 : (48...57).contains(byte)
              }) else { return false }
        let pieces = value.split(separator: "-", omittingEmptySubsequences: false)
        guard pieces.count == 3, pieces[0].count == 4, pieces[1].count == 2,
              pieces[2].count == 2, let year = Int(pieces[0]),
              let month = Int(pieces[1]), let day = Int(pieces[2]), year > 0 else { return false }
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(secondsFromGMT: 0)!
        let components = DateComponents(year: year, month: month, day: day)
        guard let date = calendar.date(from: components) else { return false }
        let actual = calendar.dateComponents([.year, .month, .day], from: date)
        return actual.year == year && actual.month == month && actual.day == day
    }
}

@MainActor
protocol TasksRepository {
    func listTasks() async throws -> [TaskItem]
    func createTask(_ draft: TaskDraft) async throws -> TaskItem
    func updateTask(_ task: TaskItem, draft: TaskDraft) async throws -> TaskItem
    func updateStatus(_ task: TaskItem, status: TaskStatus) async throws -> TaskItem
}

struct HTTPTasksRepository: TasksRepository {
    let client: APIClient

    init(client: APIClient) {
        self.client = client
    }

    init(baseURL: String, token: String, session: URLSession = .shared) {
        client = APIClient(baseURL: baseURL, token: token, session: session)
    }

    func listTasks() async throws -> [TaskItem] {
        try await client.listTasks()
    }

    func createTask(_ draft: TaskDraft) async throws -> TaskItem {
        try await client.createTask(draft.validated())
    }

    func updateTask(_ task: TaskItem, draft: TaskDraft) async throws -> TaskItem {
        try await client.updateTask(id: task.id, draft: draft.validated(), expectedVersion: task.version)
    }

    func updateStatus(_ task: TaskItem, status: TaskStatus) async throws -> TaskItem {
        try await client.updateTaskStatus(id: task.id, status: status, expectedVersion: task.version)
    }
}

@MainActor
final class TasksStore: ObservableObject {
    @Published private(set) var tasks: [TaskItem] = []
    @Published private(set) var isLoading = false
    @Published private(set) var hasLoaded = false
    @Published var errorMessage: String?
    @Published private(set) var isSaving = false
    @Published private(set) var inFlightIDs: Set<String> = []
    @Published private(set) var undoCompletion: TaskCompletionUndo?

    private let repository: any TasksRepository
    private var writesInFlight = 0
    private var revision = 0
    private var localRevisions: [String: Int] = [:]
    private var loadGeneration = 0

    init(repository: any TasksRepository) {
        self.repository = repository
    }

    var projects: [TaskItem] {
        let parents = Set(tasks.flatMap(\.parentIDs))
        return tasks.filter {
            !$0.status.isFinished && ($0.lifecycle == .ongoing || parents.contains($0.id))
        }.sorted { $0.title.localizedStandardCompare($1.title) == .orderedAscending }
    }

    func task(id: String) -> TaskItem? {
        tasks.first { $0.id == id }
    }

    func parentNames(for task: TaskItem) -> [String] {
        task.parentIDs.compactMap { self.task(id: $0)?.title }.sorted()
    }

    func hasUnfinishedChildren(_ task: TaskItem) -> Bool {
        tasks.contains { $0.parentIDs.contains(task.id) && !$0.status.isFinished }
    }

    func items(for list: TaskList, logicalDate: String) -> [TaskItem] {
        switch list {
        case .next:
            return tasks.filter {
                $0.status == .next && ($0.scheduledDate == nil || $0.scheduledDate! <= logicalDate)
            }.sorted(by: Self.actionOrder)
        case .inbox:
            return tasks.filter { $0.status == .inbox }.sorted(by: Self.creationOrder)
        case .scheduled:
            return tasks.filter { $0.lifecycle == .finite && !$0.status.isFinished && $0.scheduledDate != nil }
                .sorted {
                    if $0.scheduledDate != $1.scheduledDate { return $0.scheduledDate! < $1.scheduledDate! }
                    return Self.actionOrder($0, $1)
                }
        case .projects:
            return projects
        case .status(let status):
            return tasks.filter { $0.status == status }.sorted(by: Self.actionOrder)
        case .project(let id):
            return tasks.filter { $0.parentIDs.contains(id) && !$0.status.isFinished }
        case .saved:
            // SavedTaskViews resolves saved queries against this same task collection.
            return []
        }
    }

    func reload() async {
        loadGeneration += 1
        let generation = loadGeneration
        let startingRevision = revision
        isLoading = true
        defer { if generation == loadGeneration { isLoading = false } }
        do {
            let result = try await repository.listTasks()
            guard generation == loadGeneration else { return }
            if startingRevision == revision {
                tasks = result
            } else {
                let current = Dictionary(uniqueKeysWithValues: tasks.map { ($0.id, $0) })
                let fetched = Set(result.map(\.id))
                tasks = result.map { item in
                    guard let local = current[item.id], local.version > item.version else { return item }
                    return local
                } + tasks.filter {
                    !fetched.contains($0.id) && (localRevisions[$0.id] ?? 0) > startingRevision
                }
            }
            let liveIDs = Set(tasks.map(\.id))
            localRevisions = localRevisions.filter { liveIDs.contains($0.key) }
            hasLoaded = true
            errorMessage = nil
        } catch {
            guard generation == loadGeneration else { return }
            errorMessage = error.localizedDescription
        }
    }

    @discardableResult
    func create(draft: TaskDraft, parentID: String? = nil) async -> Bool {
        beginWrite()
        defer { endWrite() }
        do {
            var value = draft
            if let parentID {
                value.parentIDs.append(parentID)
                if value.status == .inbox { value.status = .todo }
            }
            let saved = try await repository.createTask(value.validated())
            apply(saved)
            errorMessage = nil
            return true
        } catch {
            errorMessage = error.localizedDescription
            return false
        }
    }

    @discardableResult
    func update(task: TaskItem, draft: TaskDraft) async -> Bool {
        guard !inFlightIDs.contains(task.id) else { return false }
        beginWrite(id: task.id)
        defer { endWrite(id: task.id) }
        do {
            let saved = try await repository.updateTask(task, draft: draft.validated())
            apply(saved)
            errorMessage = nil
            return true
        } catch {
            errorMessage = error.localizedDescription
            return false
        }
    }

    @discardableResult
    func complete(_ task: TaskItem) async -> Bool {
        guard task.canComplete, !inFlightIDs.contains(task.id) else { return false }
        beginWrite(id: task.id)
        defer { endWrite(id: task.id) }
        do {
            let saved = try await repository.updateStatus(task, status: .done)
            apply(saved)
            undoCompletion = TaskCompletionUndo(taskID: task.id, title: saved.title,
                                                previousStatus: task.status, completedVersion: saved.version)
            errorMessage = nil
            return true
        } catch {
            errorMessage = error.localizedDescription
            return false
        }
    }

    @discardableResult
    func undo() async -> Bool {
        guard let undo = undoCompletion, var task = task(id: undo.taskID),
              !inFlightIDs.contains(undo.taskID) else { return false }
        guard task.status == .done, task.version == undo.completedVersion else {
            errorMessage = TasksError.staleTask.localizedDescription
            return false
        }
        task.version = undo.completedVersion
        beginWrite(id: task.id)
        defer { endWrite(id: task.id) }
        do {
            let saved = try await repository.updateStatus(task, status: undo.previousStatus)
            apply(saved)
            if undoCompletion == undo { undoCompletion = nil }
            errorMessage = nil
            return true
        } catch {
            errorMessage = error.localizedDescription
            return false
        }
    }

    private func apply(_ saved: TaskItem) {
        revision += 1
        localRevisions[saved.id] = revision
        if let index = tasks.firstIndex(where: { $0.id == saved.id }) {
            if tasks[index].version <= saved.version { tasks[index] = saved }
        } else {
            tasks.append(saved)
        }
    }

    private func beginWrite(id: String? = nil) {
        writesInFlight += 1
        isSaving = true
        if let id { inFlightIDs.insert(id) }
    }

    private func endWrite(id: String? = nil) {
        writesInFlight -= 1
        isSaving = writesInFlight > 0
        if let id { inFlightIDs.remove(id) }
    }

    private static func creationOrder(_ lhs: TaskItem, _ rhs: TaskItem) -> Bool {
        if lhs.createdAt != rhs.createdAt { return lhs.createdAt < rhs.createdAt }
        return lhs.id < rhs.id
    }

    private static func actionOrder(_ lhs: TaskItem, _ rhs: TaskItem) -> Bool {
        if lhs.dueAt != rhs.dueAt {
            switch (lhs.dueAt, rhs.dueAt) {
            case (.some(let left), .some(let right)): return left < right
            case (.some, .none): return true
            case (.none, .some): return false
            case (.none, .none): break
            }
        }
        if lhs.priority != rhs.priority { return lhs.priority > rhs.priority }
        return creationOrder(lhs, rhs)
    }
}

@MainActor
final class PreviewTasksRepository: TasksRepository {
    private var items: [TaskItem]
    private var creations: [CreationKey: String] = [:]

    private struct CreationKey: Hashable {
        let draftID: String
        let payload: Data
    }

    init(tasks: [TaskItem] = []) {
        items = tasks
    }

    func listTasks() async throws -> [TaskItem] { items }

    func createTask(_ draft: TaskDraft) async throws -> TaskItem {
        let value = try draft.validated()
        let encoder = JSONEncoder()
        encoder.outputFormatting = .sortedKeys
        encoder.dateEncodingStrategy = .iso8601
        let key = CreationKey(draftID: value.creationID, payload: try encoder.encode(value))
        if let id = creations[key], let created = items.first(where: { $0.id == id }) {
            return created
        }
        let id = UUID().uuidString.lowercased()
        try validateParents(value.parentIDs, taskID: id)
        let now = Date()
        let task = TaskItem(id: id, title: value.title, description: value.description,
                            lifecycle: value.lifecycle, status: value.status, priority: value.priority,
                            scheduledDate: value.scheduledDate, dueAt: value.dueAt,
                            completedAt: value.status == .done ? now : nil,
                            tags: value.tags, refIDs: value.refIDs, parentIDs: value.parentIDs,
                            createdAt: now, updatedAt: now, version: 1)
        items.append(task)
        creations[key] = id
        return task
    }

    func updateTask(_ task: TaskItem, draft: TaskDraft) async throws -> TaskItem {
        guard let index = items.firstIndex(where: { $0.id == task.id }) else { throw TasksError.missingTask }
        guard items[index].version == task.version else { throw TasksError.staleTask }
        let value = try draft.validated()
        try validateParents(value.parentIDs, taskID: task.id)
        var updated = items[index]
        updated.title = value.title
        updated.description = value.description
        updated.lifecycle = value.lifecycle
        updated.status = value.status
        updated.priority = value.priority
        updated.scheduledDate = value.scheduledDate
        updated.dueAt = value.dueAt
        updated.tags = value.tags
        updated.refIDs = value.refIDs
        updated.parentIDs = value.parentIDs
        updated.completedAt = value.status == .done ? (updated.completedAt ?? Date()) : nil
        updated.updatedAt = Date()
        updated.version += 1
        items[index] = updated
        return updated
    }

    func updateStatus(_ task: TaskItem, status: TaskStatus) async throws -> TaskItem {
        guard let index = items.firstIndex(where: { $0.id == task.id }) else { throw TasksError.missingTask }
        guard items[index].version == task.version else { throw TasksError.staleTask }
        guard status.lifecycle == task.lifecycle else { throw TasksError.invalidStatus }
        var updated = items[index]
        updated.status = status
        updated.completedAt = status == .done ? (updated.completedAt ?? Date()) : nil
        updated.updatedAt = Date()
        updated.version += 1
        items[index] = updated
        return updated
    }

    private func validateParents(_ parentIDs: [String], taskID: String) throws {
        for parentID in parentIDs {
            guard items.contains(where: { $0.id == parentID }) else { throw TasksError.missingTask }
            var pending = [parentID]
            var visited: Set<String> = []
            while let id = pending.popLast() {
                if id == taskID { throw TasksError.cycle }
                if visited.insert(id).inserted, let parent = items.first(where: { $0.id == id }) {
                    pending.append(contentsOf: parent.parentIDs)
                }
            }
        }
    }

    static func sample(logicalDate: String) -> PreviewTasksRepository {
        let now = Date()
        let area = TaskItem(id: "preview-area", title: "设计与创作", description: "",
                            lifecycle: .ongoing, status: .active, priority: 0,
                            scheduledDate: nil, dueAt: nil, completedAt: nil, tags: [], refIDs: [],
                            parentIDs: [], createdAt: now, updatedAt: now, version: 1)
        let project = TaskItem(id: "preview-project", title: "秋季画册", description: "准备印刷与发布。",
                               lifecycle: .finite, status: .todo, priority: 0,
                               scheduledDate: nil, dueAt: nil, completedAt: nil, tags: [], refIDs: [],
                               parentIDs: [area.id], createdAt: now, updatedAt: now, version: 1)
        let action = TaskItem(id: "preview-action", title: "给印厂发封面", description: "确认出血和纸张规格。",
                              lifecycle: .finite, status: .next, priority: 1,
                              scheduledDate: logicalDate, dueAt: nil, completedAt: nil, tags: [], refIDs: [],
                              parentIDs: [project.id], createdAt: now, updatedAt: now, version: 1)
        let inbox = TaskItem(id: "preview-inbox", title: "整理参考图片", description: "",
                             lifecycle: .finite, status: .inbox, priority: 0,
                             scheduledDate: nil, dueAt: nil, completedAt: nil, tags: [], refIDs: [],
                             parentIDs: [], createdAt: now, updatedAt: now, version: 1)
        return PreviewTasksRepository(tasks: [area, project, action, inbox])
    }
}
