import SwiftUI

struct ContentView: View {
    @AppStorage("dayloom_server_url") private var serverURL = "https://dayloom.yyang.dev"
    @AppStorage("dayloom_token") private var token = ""

    var body: some View {
        TaskWorkspace(client: APIClient(baseURL: serverURL, token: token))
            .id(ConnectionIdentity(url: serverURL, token: token))
    }
}

private struct ConnectionIdentity: Hashable {
    let url: String
    let token: String
}

struct ConnectionSettings: View {
    @AppStorage("dayloom_server_url") private var serverURL = "https://dayloom.yyang.dev"
    @AppStorage("dayloom_token") private var token = ""
    @State private var urlDraft = ""
    @State private var tokenDraft = ""
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            Form {
                TextField("Server URL", text: $urlDraft)
                    .keyboardType(.URL)
                SecureField("Bearer Token", text: $tokenDraft)
            }
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .navigationTitle("连接服务器")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        serverURL = urlDraft.trimmingCharacters(in: .whitespacesAndNewlines)
                        token = tokenDraft.trimmingCharacters(in: .whitespacesAndNewlines)
                        dismiss()
                    }
                }
            }
        }
        .onAppear { urlDraft = serverURL; tokenDraft = token }
    }
}

private struct TaskWorkspace: View {
    let client: APIClient
    @StateObject private var store: TasksStore
    @StateObject private var views: SavedTaskViews
    @State private var settings = false

    init(client: APIClient) {
        self.client = client
        _store = StateObject(wrappedValue: TasksStore(repository: HTTPTasksRepository(client: client)))
        _views = StateObject(wrappedValue: SavedTaskViews(client: client))
    }

    var body: some View {
        TabView {
            Group {
                if client.token.isEmpty { connect }
                else { TodayTasks(store: store, views: views, client: client, settings: $settings) }
            }
            .tabItem { Label("Today", systemImage: "sun.max") }
            Group {
                if client.token.isEmpty { connect }
                else { TasksView(store: store, views: views) }
            }
            .tabItem { Label("任务", systemImage: "checklist") }
            JournalView()
                .tabItem { Label("Journal", systemImage: "book.pages") }
        }
        .sheet(isPresented: $settings) { ConnectionSettings() }
    }

    private var connect: some View {
        ContentUnavailableView {
            Label("连接 DayLoom", systemImage: "checklist")
        } description: {
            Text("连接你的服务器，即可收集和整理任务。")
        } actions: {
            Button("连接服务器") { settings = true }.buttonStyle(.borderedProminent)
        }
    }
}

private struct TodayTasks: View {
    @ObservedObject var store: TasksStore
    @ObservedObject var views: SavedTaskViews
    let client: APIClient
    @Binding var settings: Bool
    @State private var selectedDay: Date = {
        Calendar.current.date(byAdding: .hour, value: -4, to: .now) ?? .now
    }()
    @State private var manage = false
    @State private var cards: [JournalCard] = []
    @State private var journalError: String?

    @State private var choosingDate = false
    @State private var editingTask: TaskItem?

    private var day: String { TasksCalendar.day(selectedDay) }

    private var selectedView: TaskSavedView? {
        views.entries.first { $0.id == views.todayViewID }
    }
    private var items: [TaskItem] {
        if let selectedView { return views.items(for: selectedView.id, from: store.tasks, logicalDate: day) }
        return store.items(for: .next, logicalDate: day)
    }
    private var list: TaskList { selectedView.map { .saved($0.id) } ?? .next }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    Button { choosingDate = true } label: {
                        HStack(spacing: 8) {
                            Text(selectedDay.formatted(.dateTime.month(.wide).day().weekday(.wide)))
                                .font(.title2.weight(.medium))
                            Image(systemName: "chevron.down").font(.caption)
                        }
                        .padding(.vertical, 6)
                    }
                    .foregroundStyle(.primary)
                    .accessibilityHint("切换日期")
                    VStack(alignment: .leading, spacing: 8) {
                        if let error = views.errorMessage ?? store.errorMessage {
                            Text(error).font(.footnote).foregroundStyle(.secondary)
                            Button("重试") { Task { await refreshTasks() } }
                        }
                        if views.hasLoaded && store.hasLoaded {
                            if !views.todayViewID.isEmpty && selectedView == nil {
                                Button("重新选择清单") { manage = true }
                            } else {
                                NavigationLink {
                                    TaskListScreen(store: store, views: views, list: list, logicalDate: day)
                                } label: {
                                    HStack {
                                        Image(systemName: "checklist")
                                        Text(selectedView?.name ?? "下一步").font(.headline)
                                        Spacer()
                                        Image(systemName: "chevron.right").font(.caption)
                                    }
                                }
                                .padding(.bottom, 5)
                                if items.isEmpty { Text("清单中没有任务").font(.subheadline).foregroundStyle(.secondary) }
                                ForEach(items.prefix(3)) { task in
                                    TaskRow(task: task, store: store, logicalDate: day) { editingTask = task }
                                }
                            }
                        } else if store.errorMessage == nil && views.errorMessage == nil { ProgressView() }
                    }
                    .padding().background(.background, in: RoundedRectangle(cornerRadius: 18))
                    if let journalError { Text(journalError).font(.footnote).foregroundStyle(.secondary) }
                    ForEach(cards) { card in
                        VStack(alignment: .leading, spacing: 8) {
                            Text(card.occurredAt, style: .time).font(.caption).foregroundStyle(.secondary)
                            Text(card.rawContent)
                        }
                        .padding().frame(maxWidth: .infinity, alignment: .leading)
                        .background(.background, in: RoundedRectangle(cornerRadius: 18))
                    }
                }.padding()
            }
            .background(Color(uiColor: .systemGroupedBackground))
            .navigationTitle("Today")
            .toolbar {
                Button { settings = true } label: { Label("设置", systemImage: "gearshape") }
            }
            .safeAreaInset(edge: .bottom) { TaskCompletionUndoBar(store: store) }
            .task { await refreshTasks() }
            .task(id: day) { cards = []; journalError = nil; await loadJournal() }
            .refreshable { await refreshTasks(); await loadJournal() }
            .sheet(item: $editingTask) { task in TaskEditorSheet(store: store, task: task) }
            .sheet(isPresented: $choosingDate) {
                NavigationStack {
                    DatePicker("日期", selection: $selectedDay, displayedComponents: .date)
                        .datePickerStyle(.graphical)
                        .padding()
                        .navigationTitle("选择日期")
                        .navigationBarTitleDisplayMode(.inline)
                        .toolbar {
                            ToolbarItem(placement: .cancellationAction) {
                                Button("今天") {
                                    selectedDay = TasksCalendar.date(from: TasksCalendar.logicalDay()) ?? .now
                                    choosingDate = false
                                }
                            }
                            ToolbarItem(placement: .confirmationAction) {
                                Button("完成") { choosingDate = false }
                            }
                        }
                }.presentationDetents([.medium, .large])
            }
            .sheet(isPresented: $manage) { TaskViewsEditor(views: views, projects: store.projects) }
        }
    }

    private func refreshTasks() async {
        async let refresh: Void = store.reload()
        try? await views.load()
        await refresh
    }

    private func loadJournal() async {
        let requestedDay = day
        do {
            let items = try await client.listCards(logicalDate: requestedDay)
            guard !Task.isCancelled, day == requestedDay else { return }
            cards = items
            journalError = nil
        } catch {
            guard !Task.isCancelled, day == requestedDay else { return }
            cards = []
            journalError = "无法读取这一天的日记。下拉可重试。"
        }
    }
}
