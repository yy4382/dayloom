import SwiftUI

struct TaskEditorSheet: View {
    @ObservedObject var store: TasksStore
    var task: TaskItem?
    var parentID: String?
    var createOngoing = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            ScrollView {
                TaskEditor(store: store, task: task, parentID: parentID, createOngoing: createOngoing, focusTitle: true) {
                    dismiss()
                }
                .padding(20)
            }
            .background(TasksStyle.paper)
            .navigationTitle(task == nil ? (createOngoing ? "新建领域" : "记一件事") : "编辑任务")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("关闭") { dismiss() }.disabled(store.isSaving)
                }
            }
        }
        .interactiveDismissDisabled(store.isSaving)
    }
}

struct TaskEditor: View {
    @ObservedObject var store: TasksStore
    let task: TaskItem?
    let parentID: String?
    let focusTitle: Bool
    let onClose: () -> Void
    @State private var draft: TaskDraft
    @State private var showSchedule = false
    @State private var showParents = false
    @State private var showMore = false
    @State private var showCaptureDetails = false
    @State private var saveError: String?
    @FocusState private var titleFocused: Bool

    init(store: TasksStore, task: TaskItem? = nil, parentID: String? = nil, createOngoing: Bool = false, focusTitle: Bool = false, onClose: @escaping () -> Void) {
        self.store = store
        self.task = task
        self.parentID = parentID
        self.focusTitle = focusTitle
        self.onClose = onClose
        var initial = TaskDraft(task: task)
        if task == nil, let parentID {
            initial.parentIDs = [parentID]
            initial.status = .todo
        }
        if createOngoing {
            initial.lifecycle = .ongoing
            initial.status = .active
        }
        _draft = State(initialValue: initial)
    }

    private var destination: String {
        if let parent = draft.parentIDs.first, let project = store.task(id: parent) { return project.title }
        return draft.lifecycle == .ongoing ? "项目与领域" : draft.status.title
    }

    private var selectedParents: String {
        let names = draft.parentIDs.compactMap { store.task(id: $0)?.title }
        return names.isEmpty ? "归入项目" : names.joined(separator: "、")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 20) {
            if task == nil {
                Label("保存到 · \(destination)", systemImage: "tray.and.arrow.down")
                    .font(.caption.weight(.medium))
                    .foregroundStyle(.secondary)
            }

            TextField(draft.lifecycle == .ongoing ? "领域名称" : "要记下什么？", text: $draft.title, axis: .vertical)
                .font(.title3.weight(.medium))
                .focused($titleFocused)
                .submitLabel(.done)
                .accessibilityIdentifier("task.title")

            if task == nil && !showCaptureDetails {
                Button("添加详情", systemImage: "slider.horizontal.3") { showCaptureDetails = true }
                    .font(.subheadline)
            } else {
                detailFields
            }

            if let saveError { TasksErrorBanner(message: saveError) }

            HStack {
                Button("取消", action: onClose)
                    .foregroundStyle(.secondary)
                Spacer()
                Button(action: save) {
                    HStack(spacing: 8) {
                        if store.isSaving { ProgressView().tint(.white) }
                        Text(task == nil ? "保存" : "保存修改")
                    }
                    .font(.subheadline.weight(.semibold))
                    .padding(.horizontal, 20)
                    .padding(.vertical, 11)
                }
                .buttonStyle(.borderedProminent)
                .tint(TasksStyle.accent)
                .disabled(draft.title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || store.isSaving)
                .accessibilityIdentifier("task.save")
            }
            .disabled(store.isSaving)
        }
        .padding(18)
        .background(Color(uiColor: .secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 18))
        .overlay(RoundedRectangle(cornerRadius: 18).stroke(TasksStyle.accent.opacity(0.15)))
        .sheet(isPresented: $showParents) {
            TaskParentPicker(store: store, taskID: task?.id, selected: $draft.parentIDs)
        }
        .task { if focusTitle { titleFocused = true } }
    }

    @ViewBuilder private var detailFields: some View {
        TextField("添加备注…", text: $draft.description, axis: .vertical)
            .font(.body)
            .lineLimit(3...8)
            .accessibilityIdentifier("task.notes")

        if draft.lifecycle == .finite {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 8) { actionButtons }
                VStack(alignment: .leading, spacing: 10) { actionButtons }
            }
            .buttonStyle(.bordered)
            .font(.caption)
        } else {
            parentButton
        }

        if showSchedule {
            VStack(alignment: .leading, spacing: 12) {
                HStack {
                    Text("计划做").font(.subheadline.weight(.semibold))
                    Spacer()
                    if draft.scheduledDate != nil {
                        Button("清除") { draft.scheduledDate = nil }.font(.subheadline)
                    }
                }
                HStack {
                    Button("今天") { draft.scheduledDate = TasksCalendar.logicalDay() }
                    Button("明天") {
                        draft.scheduledDate = TasksCalendar.logicalDay(Calendar.current.date(byAdding: .day, value: 1, to: Date()) ?? Date())
                    }
                }
                .buttonStyle(.bordered)
                DatePicker("日期", selection: scheduledDate, displayedComponents: .date)
                    .datePickerStyle(.graphical)
                Text("计划日决定在哪天出现，不会改变截止时间。")
                    .font(.caption).foregroundStyle(.secondary)
            }
            .padding(16)
            .background(TasksStyle.paper, in: RoundedRectangle(cornerRadius: 14))
        }

        DisclosureGroup("更多", isExpanded: $showMore) {
            VStack(alignment: .leading, spacing: 18) {
                Picker("状态", selection: $draft.status) {
                    ForEach(availableStatuses, id: \.self) { status in Text(status.title).tag(status) }
                }
                .pickerStyle(.menu)
                .onChange(of: draft.status) { _, newStatus in
                    if newStatus == .active || newStatus == .archived { draft.lifecycle = .ongoing }
                }

                if draft.lifecycle == .finite {
                    Picker("优先级", selection: $draft.priority) {
                        Text("普通").tag(0)
                        Text("低").tag(1)
                        Text("中").tag(2)
                        Text("高").tag(3)
                    }
                    .pickerStyle(.menu)

                    Toggle("必须完成", isOn: hasDeadline)
                    if draft.dueAt != nil {
                        DatePicker("截止时间", selection: dueDate, displayedComponents: [.date, .hourAndMinute])
                            .datePickerStyle(.compact)
                    }
                }

                if !draft.tags.isEmpty {
                    Label(draft.tags.joined(separator: " · "), systemImage: "tag")
                        .font(.subheadline).foregroundStyle(.secondary)
                }
                if !draft.refIDs.isEmpty {
                    Label("\(draft.refIDs.count) 条关联记录", systemImage: "link")
                        .font(.subheadline).foregroundStyle(.secondary)
                }
            }
            .padding(.top, 14)
        }
        .font(.subheadline)
        .tint(TasksStyle.accent)
    }

    @ViewBuilder private var actionButtons: some View {
        Button {
            draft.status = draft.status == .next ? .todo : .next
        } label: {
            Label("下一步", systemImage: draft.status == .next ? "checkmark.circle.fill" : "arrow.right.circle")
        }
        .tint(draft.status == .next ? TasksStyle.accent : .secondary)
        Button {
            withAnimation { showSchedule.toggle() }
        } label: {
            Label(draft.scheduledDate.map { TasksCalendar.label(for: $0) } ?? "安排日期", systemImage: "calendar")
        }
        parentButton
    }

    private var parentButton: some View {
        Button { showParents = true } label: {
            Label(selectedParents, systemImage: "folder")
                .lineLimit(2)
        }
        .tint(draft.parentIDs.isEmpty ? .secondary : TasksStyle.accent)
        .buttonStyle(.bordered)
        .font(.caption)
    }

    private var availableStatuses: [TaskStatus] {
        draft.lifecycle == .ongoing ? [.active, .archived] : [.inbox, .todo, .next, .waiting, .someday, .done, .canceled]
    }

    private var scheduledDate: Binding<Date> {
        Binding(get: { draft.scheduledDate.flatMap { TasksCalendar.date(from: $0) } ?? Date() },
                set: { draft.scheduledDate = TasksCalendar.day($0) })
    }

    private var hasDeadline: Binding<Bool> {
        Binding(get: { draft.dueAt != nil }, set: { draft.dueAt = $0 ? Date() : nil })
    }

    private var dueDate: Binding<Date> {
        Binding(get: { draft.dueAt ?? Date() }, set: { draft.dueAt = $0 })
    }

    private func save() {
        var savedDraft = draft
        if savedDraft.status == .inbox, savedDraft.scheduledDate != nil { savedDraft.status = .todo }
        saveError = nil
        titleFocused = false
        Task {
            let success: Bool
            if let task { success = await store.update(task: task, draft: savedDraft) }
            else {
                let retainedParent = parentID.flatMap { savedDraft.parentIDs.contains($0) ? $0 : nil }
                success = await store.create(draft: savedDraft, parentID: retainedParent)
            }
            if success { onClose() }
            else { saveError = store.errorMessage ?? "未能保存。你的输入已保留，请重试。" }
        }
    }
}

private struct TaskParentPicker: View {
    @ObservedObject var store: TasksStore
    let taskID: String?
    @Binding var selected: [String]
    @Environment(\.dismiss) private var dismiss
    @State private var search = ""

    private var candidates: [TaskItem] {
        let excluded = descendants(of: taskID)
        return store.tasks.filter {
            !excluded.contains($0.id) && !$0.status.isFinished &&
            (search.isEmpty || $0.title.localizedCaseInsensitiveContains(search))
        }.sorted { lhs, rhs in
            if lhs.lifecycle != rhs.lifecycle { return lhs.lifecycle == .ongoing }
            return lhs.title.localizedStandardCompare(rhs.title) == .orderedAscending
        }
    }

    var body: some View {
        NavigationStack {
            List {
                Section {
                    ForEach(candidates) { project in
                        Button {
                            if selected.contains(project.id) { selected.removeAll { $0 == project.id } }
                            else { selected.append(project.id) }
                        } label: {
                            HStack {
                                Image(systemName: project.lifecycle == .ongoing ? "folder" : "circle.grid.2x2")
                                    .foregroundStyle(TasksStyle.accent)
                                Text(project.title).foregroundStyle(.primary)
                                Spacer()
                                if selected.contains(project.id) {
                                    Image(systemName: "checkmark").foregroundStyle(TasksStyle.accent)
                                }
                            }
                        }
                        .accessibilityAddTraits(selected.contains(project.id) ? .isSelected : [])
                    }
                } footer: {
                    Text("可选择多个项目。任务会共享同一份状态。")
                }
            }
            .searchable(text: $search, prompt: "查找项目或任务")
            .navigationTitle("归入项目")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } }
            }
            .overlay {
                if candidates.isEmpty { ContentUnavailableView.search(text: search) }
            }
        }
        .tint(TasksStyle.accent)
    }

    private func descendants(of id: String?) -> Set<String> {
        guard let id else { return [] }
        var excluded: Set<String> = [id]
        var pending = [id]
        while let parent = pending.popLast() {
            for child in store.tasks where child.parentIDs.contains(parent) && !excluded.contains(child.id) {
                excluded.insert(child.id)
                pending.append(child.id)
            }
        }
        return excluded
    }
}
