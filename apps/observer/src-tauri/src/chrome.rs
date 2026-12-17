//! Native chrome surrounds the external page. No buttons or resize gestures
//! in the untrusted document have any IPC permissions.
use gtk::{gdk, glib::Propagation, prelude::*};
use tauri::WebviewWindow;

#[derive(Clone, Copy)]
enum Action {
    Minimize,
    ToggleMaximize,
    Close,
}

fn toggle(window: &gtk::ApplicationWindow) {
    if window.is_maximized() {
        window.unmaximize()
    } else {
        window.maximize()
    }
}

fn edge(
    win: &gtk::ApplicationWindow,
    side: gdk::WindowEdge,
    cursor: &'static str,
    width: i32,
    height: i32,
) -> gtk::EventBox {
    let area = gtk::EventBox::new();
    area.set_size_request(width, height);
    area.connect_realize(move |w| {
        if let Some(native) = w.window() {
            native.set_cursor(gdk::Cursor::from_name(&native.display(), cursor).as_ref());
        }
    });
    let weak = win.downgrade();
    area.connect_button_press_event(move |_, e| {
        if let Some(w) = weak.upgrade()
            && e.button() == 1
        {
            let (x, y) = e.root();
            w.begin_resize_drag(side, 1, x as i32, y as i32, e.time());
        }
        Propagation::Stop
    });
    area
}

pub fn attach(viewer: &WebviewWindow) -> tauri::Result<()> {
    use gdk::WindowEdge::*;
    use gtk::Orientation::Horizontal;
    let window = viewer.gtk_window()?;
    let vbox = viewer.default_vbox()?;
    let style = gtk::CssProvider::new();
    style.load_from_data(b"* { background: #EFEAE0; color: #1F4E3D; font-family: 'IBM Plex Sans', sans-serif; font-weight: 600; }
        button { border: none; box-shadow: none; border-radius: 5px; padding: 0; }
        button:hover { background: #E4DDD0; }").expect("native viewer CSS");
    let apply = |widget: &gtk::Widget| {
        widget
            .style_context()
            .add_provider(&style, gtk::STYLE_PROVIDER_PRIORITY_APPLICATION)
    };
    let bar = gtk::Box::new(Horizontal, 2);
    let drag = gtk::EventBox::new();
    let label = gtk::Label::new(Some("Proof Explorer"));
    label.set_halign(gtk::Align::Start);
    label.set_margin_start(12);
    drag.add(&label);
    apply(drag.upcast_ref());
    apply(label.upcast_ref());
    // Giving the compositor a stationary press can swallow the second
    // click on a maximized X11 window. Transfer only an actual drag.
    drag.add_events(gdk::EventMask::BUTTON1_MOTION_MASK);
    let weak = window.downgrade();
    drag.connect_button_press_event(move |_, e| {
        if e.button() == 1
            && e.event_type() == gdk::EventType::DoubleButtonPress
            && let Some(w) = weak.upgrade()
        {
            toggle(&w);
        }
        Propagation::Stop
    });
    let weak = window.downgrade();
    drag.connect_motion_notify_event(move |_, e| {
        if e.state().contains(gdk::ModifierType::BUTTON1_MASK)
            && let Some(w) = weak.upgrade()
        {
            let (x, y) = e.root();
            w.begin_move_drag(1, x as i32, y as i32, e.time());
        }
        Propagation::Stop
    });
    bar.pack_start(&drag, true, true, 0);
    for (action, title) in [
        (Action::Minimize, "Minimize"),
        (Action::ToggleMaximize, "Maximize or restore"),
        (Action::Close, "Close"),
    ] {
        let button = gtk::Button::new();
        button.set_tooltip_text(Some(title));
        button.set_size_request(38, 34);
        apply(button.upcast_ref());
        let icon = gtk::DrawingArea::new();
        icon.set_size_request(16, 16);
        icon.connect_draw(move |widget, ctx| {
            ctx.translate(
                f64::from(widget.allocated_width()) / 2.,
                f64::from(widget.allocated_height()) / 2.,
            );
            ctx.set_source_rgb(0.12, 0.30, 0.24);
            ctx.set_line_width(1.4);
            match action {
                Action::Minimize => {
                    ctx.move_to(-5., 3.);
                    ctx.line_to(5., 3.);
                }
                Action::ToggleMaximize => ctx.rectangle(-5., -5., 10., 10.),
                Action::Close => {
                    ctx.move_to(-5., -5.);
                    ctx.line_to(5., 5.);
                    ctx.move_to(-5., 5.);
                    ctx.line_to(5., -5.);
                }
            }
            let _ = ctx.stroke();
            Propagation::Stop
        });
        button.add(&icon);
        let weak = window.downgrade();
        button.connect_clicked(move |_| {
            if let Some(w) = weak.upgrade() {
                match action {
                    Action::Minimize => w.iconify(),
                    Action::ToggleMaximize => toggle(&w),
                    Action::Close => w.close(),
                }
            }
        });
        bar.pack_start(&button, false, false, 0);
    }
    let body = gtk::Box::new(Horizontal, 0);
    body.pack_start(&edge(&window, West, "w-resize", 5, -1), false, false, 0);
    for child in vbox.children() {
        vbox.remove(&child);
        body.pack_start(&child, true, true, 0);
    }
    body.pack_start(&edge(&window, East, "e-resize", 5, -1), false, false, 0);
    let strip = |left, mid, right, cursors: [&'static str; 3]| {
        let row = gtk::Box::new(Horizontal, 0);
        for (i, side) in [left, mid, right].iter().enumerate() {
            row.pack_start(&edge(&window, *side, cursors[i], 14, 6), i == 1, true, 0);
        }
        row
    };
    vbox.pack_start(
        &strip(
            NorthWest,
            North,
            NorthEast,
            ["nw-resize", "n-resize", "ne-resize"],
        ),
        false,
        false,
        0,
    );
    vbox.pack_start(&bar, false, false, 0);
    vbox.pack_start(&body, true, true, 0);
    vbox.pack_start(
        &strip(
            SouthWest,
            South,
            SouthEast,
            ["sw-resize", "s-resize", "se-resize"],
        ),
        false,
        false,
        0,
    );
    apply(vbox.upcast_ref());
    vbox.show_all();
    Ok(())
}
