import XCTest

final class TasksWorkflowTests: XCTestCase {
    @MainActor
    func testCaptureTriageCompleteUndoAndReload() throws {
        let environment = ProcessInfo.processInfo.environment
        guard let endpoint = environment["TASKS_TEST_SERVER"].flatMap(URL.init(string:)),
              ["127.0.0.1", "localhost"].contains(endpoint.host),
              let token = environment["TASKS_TEST_TOKEN"] else {
            throw XCTSkip("Set TEST_RUNNER_TASKS_TEST_SERVER and TEST_RUNNER_TASKS_TEST_TOKEN for an isolated loopback server.")
        }
        continueAfterFailure = false
        let app = XCUIApplication()
        app.launchArguments = ["-dayloom_server_url", endpoint.absoluteString, "-dayloom_token", token]
        app.launch()
        let title = "Send cover proof " + UUID().uuidString.prefix(6)
        addTeardownBlock {
            // Remove only this run's task so repeated runs retain an empty Today card.
            let collection = endpoint.appending(path: "api/v1/tasks")
            var request = URLRequest(url: collection)
            request.setValue("Bearer " + token, forHTTPHeaderField: "Authorization")
            let (data, _) = try await URLSession.shared.data(for: request)
            struct Row: Decodable { let id: String; let title: String }
            struct Page: Decodable { let items: [Row] }
            for row in try JSONDecoder().decode(Page.self, from: data).items where row.title == title {
                request.url = collection.appending(path: row.id)
                request.httpMethod = "DELETE"
                _ = try await URLSession.shared.data(for: request)
            }
        }
        app.tabBars.buttons["任务"].tap()
        let capture = app.buttons["task.capture"]
        XCTAssertTrue(capture.waitForExistence(timeout: 10))
        capture.tap()
        app.descendants(matching: .any)["task.title"].firstMatch.typeText(title)
        app.buttons["task.save"].tap()
        app.buttons["清单"].tap()
        app.buttons.containing(NSPredicate(format: "label BEGINSWITH %@", "收件箱")).firstMatch.tap()
        let item = app.buttons[title]
        XCTAssertTrue(item.waitForExistence(timeout: 8))
        item.tap()
        let editor = XCTAttachment(screenshot: app.screenshot())
        editor.name = "Organize an inbox task"
        editor.lifetime = .keepAlways
        add(editor)
        app.buttons["下一步"].firstMatch.tap()
        app.buttons["task.save"].tap()
        app.tabBars.buttons["Today"].tap()
        let complete = app.buttons["完成 " + title]
        XCTAssertTrue(complete.waitForExistence(timeout: 8))
        complete.tap()
        let undo = app.buttons["撤销完成 " + title]
        XCTAssertTrue(undo.waitForExistence(timeout: 8))
        undo.tap()
        XCTAssertTrue(complete.waitForExistence(timeout: 8))
        let screenshot = XCTAttachment(screenshot: app.screenshot())
        screenshot.name = "Today after undo"
        screenshot.lifetime = .keepAlways
        add(screenshot)
        app.terminate()
        app.launch()
        XCTAssertTrue(complete.waitForExistence(timeout: 10))
    }
}
