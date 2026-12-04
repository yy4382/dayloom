import SwiftUI

struct TasksView: View {
    @ObservedObject var store: TasksStore
    @ObservedObject var views: SavedTaskViews
    @State private var selectedList: TaskList
    @State private var showDirectory = false
    @Environment(\.horizontalSizeClass) private var sizeClass

    init(store: TasksStore, views: SavedTaskViews, initialList: TaskList = .next) {
        self.store = store
        self.views = views
        _selectedList = State(initialValue: initialList)
    }

    var body: some View {
        HStack(spacing: 0) {
            if sizeClass == .regular {
                TasksDirectory(store: store, views: views, selection: $selectedList)
                    .frame(width: 270)
                Divider()
            }
            NavigationStack {
                TaskListScreen(store: store, views: views, list: selectedList, onSelect: { selectedList = $0 })
                    .toolbar {
                        if sizeClass != .regular {
                            ToolbarItem(placement: .topBarLeading) {
                                Button { showDirectory = true } label: { Label("清单", systemImage: "sidebar.left") }
                            }
                        }
                    }
            }
        }
        .tint(TasksStyle.accent)
        .sheet(isPresented: $showDirectory) {
            NavigationStack {
                TasksDirectory(store: store, views: views, selection: $selectedList) { showDirectory = false }
                    .navigationTitle("清单")
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar {
                        ToolbarItem(placement: .confirmationAction) { Button("完成") { showDirectory = false } }
                    }
            }
            .tint(TasksStyle.accent)
        }
    }
}

private struct TasksProjectRoute: Hashable {
    let id: String
}

struct TaskListScreen: View {
    @ObservedObject var store: TasksStore
    @ObservedObject var views: SavedTaskViews
    let list: TaskList
    var logicalDate = TasksCalendar.logicalDay()
    var onSelect: ((TaskList) -> Void)?
    @State private var expandedTaskID: String?
    @State private var showCapture = false
    @State private var showProjectEditor = false
    @State private var showViewsEditor = false
    @State private var visibleTaskID: String?
    @State private var scrollPositions: [TaskList: String] = [:]
    @State private var createOngoing = false
    @State private var projectRoute: TasksProjectRoute?

    private var items: [TaskItem] {
        if case .saved(let id) = list {
            return views.items(for: id, from: store.tasks, logicalDate: logicalDate)
        }
        return store.items(for: list, logicalDate: logicalDate)
    }

    private var project: TaskItem? {
        if case .project(let id) = list { return store.task(id: id) }
        return nil
    }

    private var listTitle: String {
        if let project { return project.title }
        if case .saved(let id) = list { return views.entries.first { $0.id == id }?.name ?? "清单不可用" }
        return list.title
    }

    private var missingSavedView: Bool {
        if case .saved(let id) = list { return views.hasLoaded && !views.entries.contains { $0.id == id } }
        return false
    }

    private var subtitle: String {
        switch list {
        case .next: return "计划日已到或未设日期的下一步任务"
        case .inbox: return "等待整理的事项，最早收下的排在前面"
        case .scheduled: return "按计划日期排列，保留原来的截止时间"
        case .projects: return "持续领域与包含子任务的项目"
        case .project: return project?.lifecycle == .ongoing ? "持续领域 · 直接子任务" : "项目 · 直接子任务"
        case .saved: return "按已保存的条件筛选"
        case .status(let status): return "状态为「\(status.title)」的任务"
        }
    }

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 22) {
                header

                if let error = store.errorMessage, store.hasLoaded {
                    TasksErrorBanner(message: "未能同步。上次读取的任务仍在这里。\n\(error)", retry: reload)
                }
                if let error = views.errorMessage, case .saved = list {
                    TasksErrorBanner(message: error, retry: reload)
                }

                if !store.hasLoaded {
                    initialState
                } else if case .saved = list, !views.hasLoaded {
                    if views.errorMessage == nil {
                        ProgressView("正在读取清单…").frame(maxWidth: .infinity).padding(.vertical, 60)
                    }
                } else if missingSavedView {
                    emptyState(icon: "line.3.horizontal.decrease.circle", title: "这份清单已不存在", detail: "重新选择或创建一份清单。") {
                        Button("重新选择清单") { showViewsEditor = true }.buttonStyle(.borderedProminent)
                    }
                } else if items.isEmpty {
                    emptyList
                } else if case .scheduled = list {
                    scheduledGroups
                } else {
                    taskGroup(items)
                }
            }
            .scrollTargetLayout()
            .padding(.horizontal, 20)
            .padding(.top, 16)
            .padding(.bottom, 24)
        }
        .scrollPosition(id: $visibleTaskID, anchor: .top)
        .background(TasksStyle.paper)
        .navigationTitle("")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Menu {
                    Button("重新读取", systemImage: "arrow.clockwise", action: reload)
                    if project != nil {
                        Button("编辑项目", systemImage: "square.and.pencil") { showProjectEditor = true }
                    }
                    Button("管理清单", systemImage: "slider.horizontal.3") { showViewsEditor = true }
                } label: {
                    Image(systemName: "ellipsis.circle").frame(width: 44, height: 44)
                }
                .accessibilityLabel("清单操作")
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 10) {
            VStack(spacing: 10) {
                TaskCompletionUndoBar(store: store)
                HStack {
                    Spacer()
                    Button {
                        createOngoing = list == .projects
                        showCapture = true
                    } label: {
                        Label(project != nil ? "添加子任务" : list == .projects ? "新建领域" : "记一件事", systemImage: "plus")
                            .font(.subheadline.weight(.semibold))
                            .padding(.horizontal, 20)
                            .padding(.vertical, 15)
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(TasksStyle.accent)
                    .clipShape(Capsule())
                    .disabled(!store.hasLoaded)
                    .accessibilityIdentifier("task.capture")
                }
                .padding(.horizontal, 20)
            }
            .padding(.bottom, 10)
        }
        .sheet(isPresented: $showCapture) {
            TaskEditorSheet(store: store, parentID: project?.id, createOngoing: createOngoing)
        }
        .sheet(isPresented: $showProjectEditor) {
            if let project { TaskEditorSheet(store: store, task: project) }
        }
        .sheet(isPresented: $showViewsEditor) {
            TaskViewsEditor(views: views, projects: store.projects)
        }
        .navigationDestination(for: TasksProjectRoute.self) { route in
            AnyView(TaskListScreen(store: store, views: views, list: .project(route.id), logicalDate: logicalDate))
        }
        .navigationDestination(item: $projectRoute) { route in
            AnyView(TaskListScreen(store: store, views: views, list: .project(route.id), logicalDate: logicalDate))
        }
        .refreshable { await reloadAll() }
        .task {
            if !store.hasLoaded { await store.reload() }
            if !views.hasLoaded { try? await views.load() }
        }
        .onChange(of: list) { oldList, newList in
            if let visibleTaskID { scrollPositions[oldList] = visibleTaskID }
            visibleTaskID = scrollPositions[newList]
            expandedTaskID = nil
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .top) {
                VStack(alignment: .leading, spacing: 9) {
                    Text(listTitle).font(.largeTitle.weight(.bold)).tracking(-1)
                        .fixedSize(horizontal: false, vertical: true)
                    Text(subtitle).font(.subheadline).foregroundStyle(.secondary)
                }
                Spacer(minLength: 12)
                Image(systemName: list.symbol)
                    .font(.system(size: 26, weight: .light))
                    .foregroundStyle(TasksStyle.accent)
                    .frame(width: 58, height: 58)
                    .background(TasksStyle.accent.opacity(0.08), in: RoundedRectangle(cornerRadius: 18))
                    .accessibilityHidden(true)
            }
            if store.hasLoaded, !items.isEmpty {
                HStack {
                    Text("\(items.count) 项").font(.caption.weight(.medium)).foregroundStyle(.secondary)
                    Spacer()
                    if store.isLoading { ProgressView().controlSize(.small) }
                }
                .padding(.top, 8)
            }
            if let project, !project.description.isEmpty {
                Text(project.description).font(.subheadline).foregroundStyle(.secondary).padding(.top, 4)
            }
            if let project { TaskRelatedPanel(taskID: project.id) }
        }
        .padding(.bottom, 3)
    }

    @ViewBuilder private var initialState: some View {
        if let error = store.errorMessage {
            emptyState(icon: "wifi.exclamationmark", title: "暂时无法读取任务", detail: error) {
                Button("重试", action: reload).buttonStyle(.borderedProminent)
            }
        } else {
            HStack(spacing: 12) {
                ProgressView()
                Text("正在读取任务…").font(.subheadline).foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity).padding(.vertical, 80)
        }
    }

    @ViewBuilder private var emptyList: some View {
        switch list {
        case .inbox:
            emptyState(icon: "tray", title: "收件箱已清空", detail: "想法都已安放好，去做下一件事吧。") {
                if let onSelect {
                    Button("回到下一步") { onSelect(.next) }.buttonStyle(.borderedProminent)
                }
            }
        case .next:
            emptyState(icon: "arrow.right.circle", title: "接下来做什么？", detail: "去收件箱挑选一件事，标记为「下一步」。") {
                if let onSelect { Button("整理收件箱") { onSelect(.inbox) }.buttonStyle(.bordered) }
            }
        case .scheduled:
            emptyState(icon: "calendar", title: "还没有安排", detail: "在任务里设置「计划做」的日期，它就会出现在这里。") { EmptyView() }
        case .projects:
            emptyState(icon: "folder", title: "为目标留一个位置", detail: "创建一个持续领域，或为任何任务添加子任务。") { EmptyView() }
        case .project:
            emptyState(icon: "square.stack", title: "从第一件小事开始", detail: "添加直接子任务，把这个目标向前推进一步。") { EmptyView() }
        default:
            emptyState(icon: "checkmark.circle", title: "这里暂时没有任务", detail: "任务符合这份清单的条件时，会自动出现。") { EmptyView() }
        }
    }

    private func emptyState<Actions: View>(icon: String, title: String, detail: String, @ViewBuilder actions: () -> Actions) -> some View {
        VStack(spacing: 16) {
            Image(systemName: icon).font(.system(size: 36, weight: .ultraLight)).foregroundStyle(TasksStyle.accent)
                .frame(width: 78, height: 78)
                .background(TasksStyle.accent.opacity(0.06), in: Circle())
            Text(title).font(.title3.weight(.semibold))
            Text(detail).font(.subheadline).foregroundStyle(.secondary).multilineTextAlignment(.center)
            actions().padding(.top, 4)
        }
        .frame(maxWidth: .infinity)
        .padding(.horizontal, 24)
        .padding(.vertical, 46)
    }

    private var scheduledGroups: some View {
        let grouped = Dictionary(grouping: items) { task in
            guard let date = task.scheduledDate else { return "" }
            return date < logicalDate ? "past" : date
        }
        let keys = grouped.keys.sorted { lhs, rhs in
            if lhs == "past" { return true }
            if rhs == "past" { return false }
            return lhs < rhs
        }
        return ForEach(keys, id: \.self) { key in
            VStack(alignment: .leading, spacing: 12) {
                Text(key == "past" ? "此前计划" : TasksCalendar.label(for: key, relativeTo: logicalDate))
                    .font(.subheadline.weight(.semibold)).foregroundStyle(.secondary)
                    .padding(.leading, 4)
                taskGroup(grouped[key] ?? [])
            }
        }
    }

    private func taskGroup(_ tasks: [TaskItem]) -> some View {
        LazyVStack(spacing: 0) {
            ForEach(tasks) { task in
                VStack(spacing: 0) {
                    if task.lifecycle == .ongoing || list == .projects {
                        TaskRow(task: task, store: store, showProjects: project == nil, logicalDate: logicalDate, showsDisclosure: true) {
                            projectRoute = TasksProjectRoute(id: task.id)
                        }
                    } else {
                        TaskRow(task: task, store: store, showProjects: project == nil, logicalDate: logicalDate) {
                            withAnimation(.easeInOut(duration: 0.2)) {
                                expandedTaskID = expandedTaskID == task.id ? nil : task.id
                            }
                        }
                    }
                    if expandedTaskID == task.id {
                        VStack(alignment: .leading, spacing: 12) {
                            TaskEditor(store: store, task: task) { expandedTaskID = nil }
                            TaskRelatedPanel(taskID: task.id)
                            NavigationLink(value: TasksProjectRoute(id: task.id)) {
                                Label("查看子任务", systemImage: "list.bullet.indent")
                                    .font(.subheadline)
                            }
                            .padding(.leading, 4)
                        }
                        .padding(.horizontal, 10).padding(.bottom, 16)
                    }
                    if task.id != tasks.last?.id { Divider().padding(.leading, 48) }
                }
                .id(task.id)
            }
        }
        .scrollTargetLayout()
        .background(Color(uiColor: .secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 20))
        .overlay(RoundedRectangle(cornerRadius: 20).stroke(Color.primary.opacity(0.035)))
    }

    private func reload() { Task { await reloadAll() } }

    private func reloadAll() async {
        await store.reload()
        try? await views.load()
    }
}

private struct TasksDirectory: View {
    @ObservedObject var store: TasksStore
    @ObservedObject var views: SavedTaskViews
    @Binding var selection: TaskList
    var onSelect: (() -> Void)?
    @State private var showViewsEditor = false

    private let primary: [TaskList] = [.next, .inbox, .scheduled, .projects]
    private let other: [TaskList] = [.status(.todo), .status(.waiting), .status(.someday), .status(.done)]

    var body: some View {
        List {
            Section {
                ForEach(primary, id: \.self) { destination in directoryRow(destination) }
            }
            if !views.entries.isEmpty {
                Section("我的清单") {
                    ForEach(views.entries) { entry in
                        directoryRow(.saved(entry.id), title: entry.name)
                    }
                }
            }
            Section("其他清单") {
                ForEach(other, id: \.self) { destination in directoryRow(destination) }
                Button { showViewsEditor = true } label: {
                    Label("管理清单", systemImage: "slider.horizontal.3").foregroundStyle(.secondary)
                }
                .padding(.vertical, 5)
            }
        }
        .listStyle(.insetGrouped)
        .scrollContentBackground(.hidden)
        .background(TasksStyle.paper)
        .sheet(isPresented: $showViewsEditor) {
            TaskViewsEditor(views: views, projects: store.projects)
        }
    }

    private func directoryRow(_ destination: TaskList, title: String? = nil) -> some View {
        Button {
            selection = destination
            onSelect?()
        } label: {
            HStack(spacing: 14) {
                Image(systemName: destination.symbol).font(.title3).frame(width: 25)
                    .foregroundStyle(TasksStyle.accent)
                Text(title ?? destination.title).foregroundStyle(.primary)
                Spacer()
                if destination == .inbox {
                    let count = store.items(for: .inbox, logicalDate: TasksCalendar.logicalDay()).count
                    if count > 0 {
                        Text("\(count)").font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                    }
                }
                if selection == destination {
                    Image(systemName: "checkmark").font(.caption.weight(.bold)).foregroundStyle(TasksStyle.accent)
                }
            }
            .padding(.vertical, 8)
        }
        .accessibilityAddTraits(selection == destination ? .isSelected : [])
    }
}

#Preview("任务") {
    TasksView(store: TasksStore(repository: PreviewTasksRepository.sample(logicalDate: TasksCalendar.logicalDay())),
              views: SavedTaskViews(client: nil))
}
