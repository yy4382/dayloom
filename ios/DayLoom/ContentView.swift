import SwiftUI

struct ContentView: View {
    @AppStorage("dayloom_server_url") private var serverURL = "https://dayloom.yyang.dev"
    @AppStorage("dayloom_token") private var token = ""

    @State private var draft = ""
    @State private var cards: [JournalCard] = []
    @State private var status = ""
    @State private var showSettings = false

    private var client: APIClient {
        APIClient(baseURL: serverURL, token: token)
    }

    var body: some View {
        NavigationStack {
            VStack {
                HStack {
                    TextField("Write journal entry...", text: $draft)
                    Button("Add") {
                        Task { await addCard() }
                    }
                    .disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
                .padding(.horizontal)

                if !status.isEmpty {
                    Text(status)
                }

                List {
                    ForEach(cards) { card in
                        VStack(alignment: .leading) {
                            Text("\(card.logicalDate) \(card.occurredAt.formatted(date: .omitted, time: .shortened))")
                            Text(card.rawContent)
                        }
                    }
                    .onDelete { offsets in
                        Task { await deleteCards(at: offsets) }
                    }
                }
                .refreshable {
                    await refresh()
                }
            }
            .navigationTitle("Journal")
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button("Reload") {
                        Task { await refresh() }
                    }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Settings") {
                        showSettings = true
                    }
                }
            }
            .sheet(isPresented: $showSettings) {
                NavigationStack {
                    Form {
                        TextField("Server URL", text: $serverURL)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                        SecureField("Bearer Token", text: $token)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                    }
                    .navigationTitle("Settings")
                    .toolbar {
                        ToolbarItem(placement: .confirmationAction) {
                            Button("Done") {
                                showSettings = false
                                Task { await refresh() }
                            }
                        }
                    }
                }
            }
            .task {
                if !token.isEmpty {
                    await refresh()
                }
            }
        }
    }

    private func refresh() async {
        status = "Loading..."
        do {
            cards = try await client.listCards()
            status = "\(cards.count) entries"
        } catch {
            status = error.localizedDescription
        }
    }

    private func addCard() async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        draft = ""
        status = "Saving..."
        do {
            _ = try await client.createCard(rawContent: text)
            await refresh()
        } catch {
            draft = text
            status = error.localizedDescription
        }
    }

    private func deleteCards(at offsets: IndexSet) async {
        let toDelete = offsets.map { cards[$0].id }
        for id in toDelete {
            do {
                try await client.deleteCard(id: id)
            } catch {
                status = error.localizedDescription
            }
        }
        await refresh()
    }
}
