pragma ComponentBehavior: Bound

import QtQuick
import QtQuick.Layouts
import Quickshell
import Quickshell.Io
import Caelestia.Config
import Caelestia.I18n
import qs.components
import qs.components.controls
import qs.services

Item {
    id: root

    property var stats: ({})
    property string failure: ""

    readonly property real progress: Math.max(0, Math.min(1, stats.progress ?? 0))
    readonly property string today: stats.today ?? "—"
    readonly property var projects: stats.projects ?? []
    readonly property real goalHours: stats.goal_hours ?? 0
    readonly property real leftHours: Math.max(0, goalHours - (stats.today_hours ?? 0))

    implicitWidth: layout.implicitWidth > 800 ? layout.implicitWidth : 840
    implicitHeight: layout.implicitHeight

    function refresh(): void {
        if (!proc.running)
            proc.running = true;
    }

    function hours(v: real): string {
        const h = Math.floor(v);
        const m = Math.round((v - h) * 60);
        if (h <= 0)
            return `${m}m`;
        return m === 0 ? `${h}h` : `${h}h ${m}m`;
    }

    Component.onCompleted: refresh()
    onVisibleChanged: {
        if (visible)
            refresh();
    }

    Timer {
        interval: 60000
        running: root.visible
        repeat: true
        onTriggered: root.refresh()
    }

    Process {
        id: proc

        command: ["tock", "status", "--json"]

        stdout: StdioCollector {
            onStreamFinished: {
                const body = text.trim();
                if (!body) {
                    root.failure = "no output from tock";
                    return;
                }
                try {
                    root.stats = JSON.parse(body);
                    root.failure = "";
                } catch (e) {
                    root.failure = "tock did not return JSON";
                }
            }
        }

        onExited: (code, status) => {
            if (code !== 0)
                root.failure = `tock exited ${code}`;
        }
    }

    ColumnLayout {
        id: layout

        anchors.fill: parent
        spacing: Tokens.spacing.medium

        RowLayout {
            Layout.leftMargin: Tokens.padding.large
            Layout.rightMargin: Tokens.padding.large
            Layout.fillWidth: true
            spacing: Tokens.spacing.largeIncreased

            Column {
                spacing: Tokens.spacing.extraSmall

                StyledText {
                    text: Tr.tr("Hackatime")
                    font: Tokens.font.body.builders.large.size(28).weight(Font.DemiBold).build()
                    color: Colours.palette.m3onSurface
                }

                StyledText {
                    text: root.failure === "" ? `${Tr.tr("today")} · ${root.stats.updated ?? ""}` : root.failure
                    font: Tokens.font.body.small
                    color: root.failure === "" ? Colours.palette.m3onSurfaceVariant : Colours.palette.m3error
                }
            }

            Item {
                Layout.fillWidth: true
            }

            Item {
                implicitWidth: 112
                implicitHeight: 112

                CircularProgress {
                    anchors.fill: parent
                    value: root.progress
                    strokeWidth: Tokens.padding.medium
                    fgColour: Colours.palette.m3primary
                    bgColour: Colours.palette.m3secondaryContainer
                }

                StyledText {
                    anchors.centerIn: parent
                    text: root.stats.percent ?? "0%"
                    font: Tokens.font.body.builders.large.size(22).weight(Font.DemiBold).build()
                    color: Colours.palette.m3onSurface
                }
            }
        }

        StyledRect {
            Layout.fillWidth: true
            Layout.leftMargin: Tokens.padding.large
            Layout.rightMargin: Tokens.padding.large
            implicitHeight: details.implicitHeight + Tokens.padding.medium * 2
            radius: Tokens.rounding.extraLarge
            color: Colours.palette.m3surfaceContainerHigh

            RowLayout {
                id: details

                anchors.left: parent.left
                anchors.right: parent.right
                anchors.verticalCenter: parent.verticalCenter
                anchors.leftMargin: Tokens.padding.largeIncreased
                anchors.rightMargin: Tokens.padding.largeIncreased
                spacing: Tokens.spacing.largeIncreased

                Column {
                    spacing: Tokens.spacing.extraSmall

                    StyledText {
                        text: root.today
                        font: Tokens.font.body.builders.large.size(44).weight(Font.DemiBold).build()
                        color: Colours.palette.m3onSurface
                    }

                    StyledText {
                        text: `${Tr.tr("coded today")} · ${Tr.tr("goal")} ${root.hours(root.goalHours)}`
                        font: Tokens.font.body.small
                        color: Colours.palette.m3onSurfaceVariant
                    }
                }

                Item {
                    Layout.fillWidth: true
                }

                Column {
                    spacing: Tokens.spacing.extraSmall

                    StyledText {
                        text: root.leftHours > 0 ? root.hours(root.leftHours) : Tr.tr("goal reached")
                        font: Tokens.font.body.builders.medium.weight(Font.DemiBold).build()
                        color: root.leftHours > 0 ? Colours.palette.m3primary : Colours.palette.m3tertiary
                    }

                    StyledText {
                        text: root.leftHours > 0 ? Tr.tr("left today") : "✓"
                        font: Tokens.font.body.small
                        color: Colours.palette.m3onSurfaceVariant
                    }
                }

                Column {
                    spacing: Tokens.spacing.extraSmall

                    StyledText {
                        Layout.maximumWidth: 200
                        text: root.projects.length > 0 ? root.projects[0].name : "—"
                        font: Tokens.font.body.builders.medium.weight(Font.DemiBold).build()
                        color: Colours.palette.m3onSurface
                        elide: Text.ElideRight
                    }

                    StyledText {
                        text: Tr.tr("top project")
                        font: Tokens.font.body.small
                        color: Colours.palette.m3onSurfaceVariant
                    }
                }
            }
        }

        StyledRect {
            Layout.fillWidth: true
            Layout.leftMargin: Tokens.padding.large
            Layout.rightMargin: Tokens.padding.large
            Layout.bottomMargin: Tokens.padding.small
            implicitHeight: projectList.implicitHeight + Tokens.padding.medium * 2
            radius: Tokens.rounding.extraLarge
            color: Colours.palette.m3surfaceContainerHigh

            ColumnLayout {
                id: projectList

                anchors.left: parent.left
                anchors.right: parent.right
                anchors.verticalCenter: parent.verticalCenter
                anchors.margins: Tokens.padding.largeIncreased
                spacing: Tokens.spacing.small

                Repeater {
                    model: root.projects

                    delegate: RowLayout {
                        id: projectRow

                        required property var modelData

                        Layout.fillWidth: true
                        spacing: Tokens.spacing.medium

                        StyledText {
                            Layout.preferredWidth: 220
                            text: projectRow.modelData.name
                            font: Tokens.font.body.small
                            color: Colours.palette.m3onSurface
                            elide: Text.ElideRight
                        }

                        StyledProgressBar {
                            Layout.fillWidth: true
                            implicitHeight: Tokens.padding.small
                            value: root.projects.length > 0 && root.projects[0].hours > 0 ? projectRow.modelData.hours / root.projects[0].hours : 0
                        }

                        StyledText {
                            Layout.preferredWidth: 60
                            horizontalAlignment: Text.AlignRight
                            text: `${projectRow.modelData.hours.toFixed(1)}h`
                            font: Tokens.font.body.small
                            color: Colours.palette.m3onSurfaceVariant
                        }
                    }
                }

                StyledText {
                    visible: root.projects.length === 0
                    text: Tr.tr("nothing tracked yet today")
                    font: Tokens.font.body.small
                    color: Colours.palette.m3onSurfaceVariant
                }
            }
        }
    }
}
